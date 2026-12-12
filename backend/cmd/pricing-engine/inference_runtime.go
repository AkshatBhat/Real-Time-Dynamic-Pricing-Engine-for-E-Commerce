package main

import (
	"context"
	"dynamic-pricing-engine/backend/internal/config"
	"dynamic-pricing-engine/backend/internal/inference"
	"fmt"
	"log"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

type predictor interface {
	Predict(ctx context.Context, request inference.PredictRequest) (inference.PredictResponse, error)
	Close() error
}

type inferenceRuntime struct {
	mode          string
	failurePolicy string
	schemaVersion string
	client        predictor
	readLastPrice func(productID string) (float64, error)
}

func newInferenceRuntime(cfg config.PricingEngineConfig, rdb *redis.Client) (*inferenceRuntime, error) {
	runtime := &inferenceRuntime{
		mode:          cfg.InferenceMode,
		failurePolicy: cfg.InferencePolicy,
		schemaVersion: cfg.FeatureSchema,
	}

	if cfg.InferenceMode == config.InferenceModeDisabled {
		log.Printf("🔮 Inference mode disabled; using Go formula compute path")
		return runtime, nil
	}

	client, err := inference.NewGRPCClient(
		cfg.InferenceGRPCAddr,
		time.Duration(cfg.InferenceTimeoutMS)*time.Millisecond,
	)
	if err != nil {
		return nil, fmt.Errorf("init inference client: %w", err)
	}

	runtime.client = client
	runtime.readLastPrice = func(productID string) (float64, error) {
		raw, err := rdb.Get(ctx, priceKey(productID)).Result()
		if err != nil {
			return 0, err
		}
		price, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
		if err != nil {
			return 0, err
		}
		if price <= 0 {
			return 0, fmt.Errorf("last price is invalid: %.2f", price)
		}
		return price, nil
	}

	log.Printf(
		"🔮 Inference mode %q enabled (addr=%s timeout_ms=%d failure_policy=%s schema=%s)",
		cfg.InferenceMode,
		cfg.InferenceGRPCAddr,
		cfg.InferenceTimeoutMS,
		cfg.InferencePolicy,
		cfg.FeatureSchema,
	)
	return runtime, nil
}

func (runtime *inferenceRuntime) Close() error {
	if runtime == nil || runtime.client == nil {
		return nil
	}
	return runtime.client.Close()
}

func (runtime *inferenceRuntime) resolvePrice(event ProductEvent, demand int64, goPrice float64) (priceDecision, error) {
	if runtime == nil || runtime.mode == config.InferenceModeDisabled {
		return priceDecision{Price: goPrice}, nil
	}

	switch runtime.mode {
	case config.InferenceModeShadow:
		runtime.compareAsync(event, demand, goPrice)
		return priceDecision{Price: goPrice}, nil
	case config.InferenceModeActive:
		response, err := runtime.predict(event, demand)
		if err == nil && inferenceResponseOK(response) {
			return priceDecision{Price: response.PredictedPrice}, nil
		}

		if err == nil {
			err = fmt.Errorf("inference status=%q error=%q", response.Status, response.ErrorMessage)
		}

		switch runtime.failurePolicy {
		case config.InferenceFailurePolicyHoldLast:
			if runtime.readLastPrice == nil {
				return priceDecision{}, fmt.Errorf("hold_last policy requires last-price reader")
			}
			lastPrice, readErr := runtime.readLastPrice(event.ProductID)
			if readErr != nil {
				return priceDecision{}, fmt.Errorf("hold_last policy failed to read cached price: %w", readErr)
			}
			log.Printf(
				"⚠️ Inference failed for %s; applying hold_last at %.2f (reason=%v)",
				event.ProductID,
				lastPrice,
				err,
			)
			return priceDecision{Price: lastPrice}, nil
		case config.InferenceFailurePolicyFormulaFallback:
			log.Printf(
				"⚠️ Inference failed for %s; applying formula_fallback at %.2f (reason=%v)",
				event.ProductID,
				goPrice,
				err,
			)
			return priceDecision{Price: goPrice}, nil
		case config.InferenceFailurePolicySkip:
			log.Printf(
				"⚠️ Inference failed for %s; skipping this event update (reason=%v)",
				event.ProductID,
				err,
			)
			return priceDecision{Skip: true}, nil
		default:
			return priceDecision{}, fmt.Errorf("unsupported inference failure policy %q", runtime.failurePolicy)
		}
	default:
		return priceDecision{}, fmt.Errorf("unsupported inference mode %q", runtime.mode)
	}
}

func (runtime *inferenceRuntime) compareAsync(event ProductEvent, demand int64, goPrice float64) {
	go func() {
		response, err := runtime.predict(event, demand)
		if err != nil {
			log.Printf("warning: shadow inference call failed for %s: %v", event.ProductID, err)
			return
		}
		if !inferenceResponseOK(response) {
			log.Printf(
				"warning: shadow inference returned non-ok status for %s (status=%s error=%s)",
				event.ProductID,
				response.Status,
				response.ErrorMessage,
			)
			return
		}

		delta := response.PredictedPrice - goPrice
		log.Printf(
			"🧪 Shadow inference product=%s go_price=%.4f cpp_price=%.4f delta=%.6f model=%s inference_ms=%d",
			event.ProductID,
			goPrice,
			response.PredictedPrice,
			delta,
			strings.TrimSpace(response.ModelVersion),
			response.InferenceMS,
		)
	}()
}

func (runtime *inferenceRuntime) predict(event ProductEvent, demand int64) (inference.PredictResponse, error) {
	if runtime == nil || runtime.client == nil {
		return inference.PredictResponse{}, fmt.Errorf("inference client is not configured")
	}

	request := inference.PredictRequest{
		ProductID:            event.ProductID,
		EventType:            event.EventType,
		EventPrice:           event.Price,
		DemandAfterEvent:     demand,
		EventTimestamp:       event.Timestamp,
		FeatureSchemaVersion: runtime.schemaVersion,
	}
	return runtime.client.Predict(context.Background(), request)
}

func inferenceResponseOK(response inference.PredictResponse) bool {
	status := strings.ToLower(strings.TrimSpace(response.Status))
	if status != "ok" {
		return false
	}
	return response.PredictedPrice > 0 && !math.IsNaN(response.PredictedPrice) && !math.IsInf(response.PredictedPrice, 0)
}
