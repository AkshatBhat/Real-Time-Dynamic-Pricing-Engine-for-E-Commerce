#include "scorer.h"

#include <cmath>

namespace pricing_inference {

PredictOutput ScoreMock(const PredictInput &input) {
  PredictOutput output{};

  if (input.product_id.empty()) {
    output.status = "error";
    output.error_message = "product_id is required";
    return output;
  }

  if (!(input.event_type == "view" || input.event_type == "cart" || input.event_type == "purchase")) {
    output.status = "error";
    output.error_message = "event_type must be view|cart|purchase";
    return output;
  }

  if (input.event_price <= 0) {
    output.status = "error";
    output.error_message = "event_price must be > 0";
    return output;
  }

  if (input.demand_after_event < 0) {
    output.status = "error";
    output.error_message = "demand_after_event must be >= 0";
    return output;
  }

  output.predicted_price = input.event_price + (std::sqrt(static_cast<double>(input.demand_after_event)) * 5.0);
  output.status = "ok";
  output.error_message = "";
  return output;
}

}  // namespace pricing_inference
