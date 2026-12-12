#pragma once

#include <string>

namespace pricing_inference {

struct PredictInput {
  std::string product_id;
  std::string event_type;
  double event_price;
  long long demand_after_event;
};

struct PredictOutput {
  double predicted_price;
  std::string status;
  std::string error_message;
};

PredictOutput ScoreMock(const PredictInput &input);

}  // namespace pricing_inference
