package inference

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jhump/protoreflect/desc"
	"github.com/jhump/protoreflect/desc/protoparse"
	"github.com/jhump/protoreflect/dynamic"
	"github.com/jhump/protoreflect/dynamic/grpcdynamic"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

const (
	predictMethodName = "PredictPrice"
	healthMethodName  = "Health"
)

const pricingInferenceProto = `syntax = "proto3";

package pricinginference;

option go_package = "dynamic-pricing-engine/backend/internal/inference/pb;pricinginferencepb";

service PricingInferenceService {
  rpc PredictPrice(PredictPriceRequest) returns (PredictPriceResponse);
  rpc Health(HealthRequest) returns (HealthResponse);
}

message PredictPriceRequest {
  string product_id = 1;
  string event_type = 2;
  double event_price = 3;
  int64 demand_after_event = 4;
  int64 event_timestamp = 5;
  string feature_schema_version = 6;
}

message PredictPriceResponse {
  double predicted_price = 1;
  string model_version = 2;
  int64 inference_ms = 3;
  string status = 4;
  string error_message = 5;
}

message HealthRequest {}

message HealthResponse {
  bool healthy = 1;
  string status = 2;
}
`

var (
	descriptorOnce  sync.Once
	predictMethod   *desc.MethodDescriptor
	healthMethod    *desc.MethodDescriptor
	descriptorError error
)

type PredictRequest struct {
	ProductID            string
	EventType            string
	EventPrice           float64
	DemandAfterEvent     int64
	EventTimestamp       int64
	FeatureSchemaVersion string
}

type PredictResponse struct {
	PredictedPrice float64
	ModelVersion   string
	InferenceMS    int64
	Status         string
	ErrorMessage   string
}

type Client struct {
	conn          *grpc.ClientConn
	stub          grpcdynamic.Stub
	predictMethod *desc.MethodDescriptor
	healthMethod  *desc.MethodDescriptor
	timeout       time.Duration
}

func NewGRPCClient(addr string, timeout time.Duration) (*Client, error) {
	trimmedAddr := strings.TrimSpace(addr)
	if trimmedAddr == "" {
		return nil, fmt.Errorf("inference grpc address cannot be empty")
	}
	if timeout <= 0 {
		return nil, fmt.Errorf("inference timeout must be > 0")
	}

	predictDesc, healthDesc, err := loadMethodDescriptors()
	if err != nil {
		return nil, err
	}

	// round_robin spreads calls across every address the target resolves to.
	// With a Kubernetes headless Service (dns:///cpp-inference-headless:50051)
	// that is every sidecar pod; with a single address it behaves like pick_first.
	conn, err := grpc.NewClient(
		trimmedAddr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultServiceConfig(`{"loadBalancingConfig":[{"round_robin":{}}]}`),
	)
	if err != nil {
		return nil, fmt.Errorf("create inference grpc client: %w", err)
	}

	return &Client{
		conn:          conn,
		stub:          grpcdynamic.NewStub(conn),
		predictMethod: predictDesc,
		healthMethod:  healthDesc,
		timeout:       timeout,
	}, nil
}

func (c *Client) Predict(ctx context.Context, request PredictRequest) (PredictResponse, error) {
	if c == nil {
		return PredictResponse{}, fmt.Errorf("inference client is nil")
	}

	callContext, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	input := dynamic.NewMessage(c.predictMethod.GetInputType())
	input.SetFieldByName("product_id", request.ProductID)
	input.SetFieldByName("event_type", request.EventType)
	input.SetFieldByName("event_price", request.EventPrice)
	input.SetFieldByName("demand_after_event", request.DemandAfterEvent)
	input.SetFieldByName("event_timestamp", request.EventTimestamp)
	input.SetFieldByName("feature_schema_version", request.FeatureSchemaVersion)

	responseMsg, err := c.stub.InvokeRpc(callContext, c.predictMethod, input)
	if err != nil {
		return PredictResponse{}, fmt.Errorf("invoke PredictPrice: %w", err)
	}

	response, ok := responseMsg.(*dynamic.Message)
	if !ok {
		return PredictResponse{}, fmt.Errorf("unexpected PredictPrice response type: %T", responseMsg)
	}

	predictedPrice, err := dynamicFloatField(response, "predicted_price")
	if err != nil {
		return PredictResponse{}, err
	}
	modelVersion, err := dynamicStringField(response, "model_version")
	if err != nil {
		return PredictResponse{}, err
	}
	inferenceMS, err := dynamicInt64Field(response, "inference_ms")
	if err != nil {
		return PredictResponse{}, err
	}
	status, err := dynamicStringField(response, "status")
	if err != nil {
		return PredictResponse{}, err
	}
	errorMessage, err := dynamicStringField(response, "error_message")
	if err != nil {
		return PredictResponse{}, err
	}

	return PredictResponse{
		PredictedPrice: predictedPrice,
		ModelVersion:   modelVersion,
		InferenceMS:    inferenceMS,
		Status:         status,
		ErrorMessage:   errorMessage,
	}, nil
}

func (c *Client) Health(ctx context.Context) error {
	if c == nil {
		return fmt.Errorf("inference client is nil")
	}

	callContext, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	input := dynamic.NewMessage(c.healthMethod.GetInputType())
	responseMsg, err := c.stub.InvokeRpc(callContext, c.healthMethod, input)
	if err != nil {
		return fmt.Errorf("invoke Health: %w", err)
	}

	response, ok := responseMsg.(*dynamic.Message)
	if !ok {
		return fmt.Errorf("unexpected Health response type: %T", responseMsg)
	}

	healthy, err := dynamicBoolField(response, "healthy")
	if err != nil {
		return err
	}
	if !healthy {
		status, _ := dynamicStringField(response, "status")
		return fmt.Errorf("inference health returned unhealthy status: %s", status)
	}

	return nil
}

func (c *Client) Close() error {
	if c == nil || c.conn == nil {
		return nil
	}
	return c.conn.Close()
}

func loadMethodDescriptors() (*desc.MethodDescriptor, *desc.MethodDescriptor, error) {
	descriptorOnce.Do(func() {
		parser := protoparse.Parser{
			Accessor: protoparse.FileContentsFromMap(map[string]string{
				"pricing_inference.proto": pricingInferenceProto,
			}),
		}

		files, err := parser.ParseFiles("pricing_inference.proto")
		if err != nil {
			descriptorError = fmt.Errorf("parse proto definition: %w", err)
			return
		}
		if len(files) != 1 {
			descriptorError = fmt.Errorf("unexpected proto parse result size: %d", len(files))
			return
		}

		service := files[0].FindService("pricinginference.PricingInferenceService")
		if service == nil {
			descriptorError = fmt.Errorf("service pricinginference.PricingInferenceService not found in proto")
			return
		}

		predictMethod = service.FindMethodByName(predictMethodName)
		if predictMethod == nil {
			descriptorError = fmt.Errorf("method %s not found in proto", predictMethodName)
			return
		}

		healthMethod = service.FindMethodByName(healthMethodName)
		if healthMethod == nil {
			descriptorError = fmt.Errorf("method %s not found in proto", healthMethodName)
			return
		}
	})

	if descriptorError != nil {
		return nil, nil, descriptorError
	}

	return predictMethod, healthMethod, nil
}

func dynamicStringField(message *dynamic.Message, fieldName string) (string, error) {
	value, err := message.TryGetFieldByName(fieldName)
	if err != nil {
		return "", fmt.Errorf("read field %s: %w", fieldName, err)
	}
	text, ok := value.(string)
	if !ok {
		return "", fmt.Errorf("field %s expected string, got %T", fieldName, value)
	}
	return text, nil
}

func dynamicFloatField(message *dynamic.Message, fieldName string) (float64, error) {
	value, err := message.TryGetFieldByName(fieldName)
	if err != nil {
		return 0, fmt.Errorf("read field %s: %w", fieldName, err)
	}
	number, ok := value.(float64)
	if !ok {
		return 0, fmt.Errorf("field %s expected float64, got %T", fieldName, value)
	}
	return number, nil
}

func dynamicInt64Field(message *dynamic.Message, fieldName string) (int64, error) {
	value, err := message.TryGetFieldByName(fieldName)
	if err != nil {
		return 0, fmt.Errorf("read field %s: %w", fieldName, err)
	}
	number, ok := value.(int64)
	if !ok {
		return 0, fmt.Errorf("field %s expected int64, got %T", fieldName, value)
	}
	return number, nil
}

func dynamicBoolField(message *dynamic.Message, fieldName string) (bool, error) {
	value, err := message.TryGetFieldByName(fieldName)
	if err != nil {
		return false, fmt.Errorf("read field %s: %w", fieldName, err)
	}
	flag, ok := value.(bool)
	if !ok {
		return false, fmt.Errorf("field %s expected bool, got %T", fieldName, value)
	}
	return flag, nil
}
