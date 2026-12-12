#pragma once

#include <cstdint>
#include <string>

namespace pricing_inference {

struct PredictInput {
  std::string product_id;
  std::string event_type;
  double event_price;           // catalog base price of the product
  long long demand_after_event; // weighted demand score from the Go engine
  int64_t event_timestamp_ms = 0;
};

struct PredictOutput {
  double predicted_price = 0.0;
  double purchase_probability = -1.0;  // < 0 when the scorer has no model
  std::string status;
  std::string error_message;
};

// Returns an empty string when the input is valid, otherwise the reason.
std::string ValidateInput(const PredictInput &input);

// Formula-parity scorer: event_price + sqrt(demand) * 5. Used when no model is loaded.
PredictOutput ScoreMock(const PredictInput &input);

}  // namespace pricing_inference
