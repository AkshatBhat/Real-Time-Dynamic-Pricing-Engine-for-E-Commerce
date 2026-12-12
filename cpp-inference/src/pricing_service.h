#pragma once

#include <memory>
#include <string>

#include <grpcpp/grpcpp.h>

#include "pricing_inference.grpc.pb.h"

namespace pricing_inference {

class PricingModel;  // defined in model.h (only built when ONNX Runtime is available)

class PricingInferenceServiceImpl final : public pricinginference::PricingInferenceService::Service {
 public:
  // Without a model the service uses the formula-parity mock scorer.
  PricingInferenceServiceImpl() = default;
  PricingInferenceServiceImpl(std::shared_ptr<const PricingModel> model, std::string model_version);

  grpc::Status PredictPrice(grpc::ServerContext *context,
                            const pricinginference::PredictPriceRequest *request,
                            pricinginference::PredictPriceResponse *response) override;

  grpc::Status Health(grpc::ServerContext *context,
                      const pricinginference::HealthRequest *request,
                      pricinginference::HealthResponse *response) override;

  const std::string &model_version() const { return model_version_; }

 private:
  std::shared_ptr<const PricingModel> model_;
  std::string model_version_ = "mock-parity-v1";
};

}  // namespace pricing_inference
