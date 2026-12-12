package main

import (
	"context"
	"dynamic-pricing-engine/backend/internal/config"
	"dynamic-pricing-engine/backend/internal/inference"
	"errors"
	"math"
	"testing"
	"time"
)

type fakePredictor struct {
	response inference.PredictResponse
	err      error
	calls    chan inference.PredictRequest
}

func (f *fakePredictor) Predict(ctx context.Context, request inference.PredictRequest) (inference.PredictResponse, error) {
	if f.calls != nil {
		select {
		case f.calls <- request:
		default:
		}
	}
	if f.err != nil {
		return inference.PredictResponse{}, f.err
	}
	return f.response, nil
}

func (f *fakePredictor) Close() error {
	return nil
}

func TestInferenceRuntimeActiveUsesPredictedPrice(t *testing.T) {
	runtime := &inferenceRuntime{
		mode:          config.InferenceModeActive,
		failurePolicy: config.InferenceFailurePolicyHoldLast,
		schemaVersion: "v1",
		client: &fakePredictor{
			response: inference.PredictResponse{
				PredictedPrice: 245.5,
				Status:         "ok",
				ModelVersion:   "mock-parity-v1",
			},
		},
		readLastPrice: func(productID string) (float64, error) {
			t.Fatalf("hold_last fallback should not be used when inference succeeds")
			return 0, nil
		},
	}

	decision, err := runtime.resolvePrice(ProductEvent{ProductID: "PA", EventType: "view", Price: 200, Timestamp: 1700000000}, 9, 215)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if decision.Skip {
		t.Fatalf("expected non-skip decision")
	}
	if math.Abs(decision.Price-245.5) > 0.00001 {
		t.Fatalf("unexpected decision price: %.5f", decision.Price)
	}
}

func TestInferenceRuntimeActiveHoldLastOnFailure(t *testing.T) {
	runtime := &inferenceRuntime{
		mode:          config.InferenceModeActive,
		failurePolicy: config.InferenceFailurePolicyHoldLast,
		schemaVersion: "v1",
		client: &fakePredictor{
			err: errors.New("grpc unavailable"),
		},
		readLastPrice: func(productID string) (float64, error) {
			return 123.45, nil
		},
	}

	decision, err := runtime.resolvePrice(ProductEvent{ProductID: "PA", EventType: "cart", Price: 100}, 4, 110)
	if err != nil {
		t.Fatalf("expected hold_last fallback, got error: %v", err)
	}
	if math.Abs(decision.Price-123.45) > 0.00001 {
		t.Fatalf("unexpected hold_last price: %.5f", decision.Price)
	}
}

func TestInferenceRuntimeActiveFormulaFallbackOnFailure(t *testing.T) {
	runtime := &inferenceRuntime{
		mode:          config.InferenceModeActive,
		failurePolicy: config.InferenceFailurePolicyFormulaFallback,
		schemaVersion: "v1",
		client: &fakePredictor{
			err: errors.New("timeout"),
		},
	}

	decision, err := runtime.resolvePrice(ProductEvent{ProductID: "PB", EventType: "purchase", Price: 150}, 16, 170)
	if err != nil {
		t.Fatalf("expected formula fallback without error, got %v", err)
	}
	if decision.Skip {
		t.Fatalf("expected non-skip fallback")
	}
	if math.Abs(decision.Price-170) > 0.00001 {
		t.Fatalf("unexpected fallback price: %.5f", decision.Price)
	}
}

func TestInferenceRuntimeActiveSkipOnFailure(t *testing.T) {
	runtime := &inferenceRuntime{
		mode:          config.InferenceModeActive,
		failurePolicy: config.InferenceFailurePolicySkip,
		schemaVersion: "v1",
		client: &fakePredictor{
			err: errors.New("timeout"),
		},
	}

	decision, err := runtime.resolvePrice(ProductEvent{ProductID: "PC", EventType: "view", Price: 90}, 2, 97.07)
	if err != nil {
		t.Fatalf("expected skip without error, got %v", err)
	}
	if !decision.Skip {
		t.Fatalf("expected skip decision")
	}
}

func TestInferenceRuntimeShadowReturnsGoPriceAndInvokesPredictor(t *testing.T) {
	calls := make(chan inference.PredictRequest, 1)
	runtime := &inferenceRuntime{
		mode:          config.InferenceModeShadow,
		failurePolicy: config.InferenceFailurePolicyHoldLast,
		schemaVersion: "v7",
		client: &fakePredictor{
			response: inference.PredictResponse{PredictedPrice: 101.5, Status: "ok", ModelVersion: "mock-v1"},
			calls:    calls,
		},
	}

	decision, err := runtime.resolvePrice(ProductEvent{ProductID: "PJ", EventType: "view", Price: 99, Timestamp: 1700000000}, 1, 104)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if decision.Skip {
		t.Fatalf("shadow mode should not skip")
	}
	if math.Abs(decision.Price-104) > 0.00001 {
		t.Fatalf("shadow mode should keep go price, got %.5f", decision.Price)
	}

	select {
	case request := <-calls:
		if request.ProductID != "PJ" {
			t.Fatalf("unexpected predictor product: %q", request.ProductID)
		}
		if request.FeatureSchemaVersion != "v7" {
			t.Fatalf("unexpected schema version sent to predictor: %q", request.FeatureSchemaVersion)
		}
	case <-time.After(1 * time.Second):
		t.Fatalf("timed out waiting for shadow predictor invocation")
	}
}

func TestInferenceRuntimeDisabledAlwaysUsesGoFormulaPrice(t *testing.T) {
	runtime := &inferenceRuntime{mode: config.InferenceModeDisabled}

	decision, err := runtime.resolvePrice(ProductEvent{ProductID: "PA", EventType: "view", Price: 100}, 1, 105)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if decision.Skip {
		t.Fatalf("disabled mode must not skip")
	}
	if math.Abs(decision.Price-105) > 0.00001 {
		t.Fatalf("disabled mode should keep go price, got %.5f", decision.Price)
	}
}
