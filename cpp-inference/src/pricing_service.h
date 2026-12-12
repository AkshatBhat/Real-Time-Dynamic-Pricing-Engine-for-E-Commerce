#pragma once

#include <grpcpp/grpcpp.h>

#include "pricing_inference.grpc.pb.h"

namespace pricing_inference {

class PricingInferenceServiceImpl final : public pricinginference::PricingInferenceService::Service {
 public:
  grpc::Status PredictPrice(grpc::ServerContext *context,
                            const pricinginference::PredictPriceRequest *request,
                            pricinginference::PredictPriceResponse *response) override;

  grpc::Status Health(grpc::ServerContext *context,
                      const pricinginference::HealthRequest *request,
                      pricinginference::HealthResponse *response) override;
};

}  // namespace pricing_inference
