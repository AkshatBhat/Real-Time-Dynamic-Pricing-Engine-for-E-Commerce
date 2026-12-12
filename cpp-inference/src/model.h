#pragma once

// Purchase-probability model (LightGBM exported to ONNX, see ml/train.py) and
// the revenue-maximizing price policy built on top of it.

#include <array>
#include <memory>
#include <string>
#include <vector>

#include <onnxruntime_cxx_api.h>

#include "scorer.h"

namespace pricing_inference {

// Feature order must match FEATURES in ml/train.py.
constexpr size_t kNumFeatures = 4;  // rel_price, log_demand, is_cart, hour_utc
using FeatureRow = std::array<float, kNumFeatures>;

class PricingModel {
 public:
  // Returns nullptr and sets *error on failure.
  static std::unique_ptr<PricingModel> Load(const std::string &onnx_path, std::string *error);

  // P(purchase) for each row. Thread-safe: ONNX Runtime allows concurrent Run() on one session.
  std::vector<float> PredictProba(const std::vector<FeatureRow> &rows) const;

 private:
  PricingModel(const std::string &onnx_path);

  Ort::Env env_;
  mutable Ort::Session session_;  // Run() is non-const in the C++ API but safe to call concurrently
  std::string input_name_;
  std::string probability_output_name_;
};

struct PricePolicy {
  // Guardrails: never price outside [min_ratio, max_ratio] x base price.
  double min_ratio = 0.85;
  double max_ratio = 1.30;
  double step = 0.01;
};

// Builds the model features for one candidate price ratio.
FeatureRow BuildFeatures(const PredictInput &input, double price_ratio);

// Scores every candidate price in the policy band in one batch and returns the
// one with the highest expected revenue (price x P(purchase)).
PredictOutput ScoreWithModel(const PredictInput &input, const PricingModel &model,
                             const PricePolicy &policy = PricePolicy{});

}  // namespace pricing_inference
