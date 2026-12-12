#include "pricing_service.h"

#include <atomic>
#include <chrono>
#include <cstdint>
#include <iostream>
#include <sstream>
#include <string>

#include "scorer.h"
#ifdef PRICING_HAVE_ONNXRUNTIME
#include "model.h"
#endif

namespace pricing_inference {

namespace {

std::atomic<uint64_t> g_request_counter{0};

std::string NextRequestID() {
  const uint64_t counter = ++g_request_counter;
  const auto now_ms = std::chrono::duration_cast<std::chrono::milliseconds>(
                          std::chrono::system_clock::now().time_since_epoch())
                          .count();
  std::ostringstream id;
  id << now_ms << "-" << counter;
  return id.str();
}

void LogStructured(const std::string &request_id,
                   const std::string &product_id,
                   long long latency_us,
                   const PredictOutput &output) {
  std::cout << "{\"request_id\":\"" << request_id << "\","
            << "\"product_id\":\"" << product_id << "\","
            << "\"latency_us\":" << latency_us << ","
            << "\"price\":" << output.predicted_price << ","
            << "\"p_buy\":" << output.purchase_probability << ","
            << "\"status\":\"" << output.status << "\"}" << std::endl;
}

}  // namespace

PricingInferenceServiceImpl::PricingInferenceServiceImpl(std::shared_ptr<const PricingModel> model,
                                                         std::string model_version)
    : model_(std::move(model)), model_version_(std::move(model_version)) {}

grpc::Status PricingInferenceServiceImpl::PredictPrice(
    grpc::ServerContext * /*context*/,
    const pricinginference::PredictPriceRequest *request,
    pricinginference::PredictPriceResponse *response) {
  const std::string request_id = NextRequestID();
  const auto start = std::chrono::steady_clock::now();

  PredictInput input{};
  input.product_id = request->product_id();
  input.event_type = request->event_type();
  input.event_price = request->event_price();
  input.demand_after_event = request->demand_after_event();
  input.event_timestamp_ms = request->event_timestamp();

  PredictOutput output;
#ifdef PRICING_HAVE_ONNXRUNTIME
  if (model_) {
    output = ScoreWithModel(input, *model_);
  } else {
    output = ScoreMock(input);
  }
#else
  output = ScoreMock(input);
#endif

  response->set_predicted_price(output.predicted_price);
  response->set_model_version(model_version_);
  response->set_status(output.status);
  response->set_error_message(output.error_message);

  const auto end = std::chrono::steady_clock::now();
  const auto latency_us =
      std::chrono::duration_cast<std::chrono::microseconds>(end - start).count();
  response->set_inference_ms(latency_us / 1000);

  LogStructured(request_id, request->product_id(), latency_us, output);

  return grpc::Status::OK;
}

grpc::Status PricingInferenceServiceImpl::Health(
    grpc::ServerContext * /*context*/,
    const pricinginference::HealthRequest * /*request*/,
    pricinginference::HealthResponse *response) {
  response->set_healthy(true);
  response->set_status("ok");
  return grpc::Status::OK;
}

}  // namespace pricing_inference
