#include <iostream>

#include <grpcpp/grpcpp.h>

#include "pricing_service.h"

int main() {
  pricing_inference::PricingInferenceServiceImpl service;

  grpc::ServerContext health_context;
  pricinginference::HealthRequest health_request;
  pricinginference::HealthResponse health_response;
  grpc::Status health_status = service.Health(&health_context, &health_request, &health_response);
  if (health_status.ok() == false) {
    std::cerr << "health RPC returned non-ok gRPC status" << std::endl;
    return 1;
  }
  if (health_response.healthy() == false || health_response.status() != "ok") {
    std::cerr << "health RPC returned unexpected payload" << std::endl;
    return 1;
  }

  grpc::ServerContext predict_context;
  pricinginference::PredictPriceRequest predict_request;
  pricinginference::PredictPriceResponse predict_response;
  predict_request.set_product_id("PA");
  predict_request.set_event_type("view");
  predict_request.set_event_price(100.0);
  predict_request.set_demand_after_event(4);

  grpc::Status predict_status = service.PredictPrice(&predict_context, &predict_request, &predict_response);
  if (predict_status.ok() == false) {
    std::cerr << "predict RPC returned non-ok gRPC status" << std::endl;
    return 1;
  }
  if (predict_response.status() != "ok") {
    std::cerr << "predict RPC status field should be ok for valid payload" << std::endl;
    return 1;
  }

  return 0;
}
