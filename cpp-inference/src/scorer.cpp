#include "scorer.h"

#include <cmath>

namespace pricing_inference {

std::string ValidateInput(const PredictInput &input) {
  if (input.product_id.empty()) {
    return "product_id is required";
  }
  if (!(input.event_type == "view" || input.event_type == "cart" || input.event_type == "purchase")) {
    return "event_type must be view|cart|purchase";
  }
  if (!(input.event_price > 0)) {
    return "event_price must be > 0";
  }
  if (input.demand_after_event < 0) {
    return "demand_after_event must be >= 0";
  }
  return "";
}

PredictOutput ScoreMock(const PredictInput &input) {
  PredictOutput output{};
  output.error_message = ValidateInput(input);
  if (!output.error_message.empty()) {
    output.status = "error";
    return output;
  }

  output.predicted_price = input.event_price + (std::sqrt(static_cast<double>(input.demand_after_event)) * 5.0);
  output.status = "ok";
  return output;
}

}  // namespace pricing_inference
