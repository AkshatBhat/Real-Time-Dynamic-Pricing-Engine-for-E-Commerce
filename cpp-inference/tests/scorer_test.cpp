#include <cmath>
#include <iostream>

#include "scorer.h"

int main() {
  using pricing_inference::PredictInput;
  using pricing_inference::PredictOutput;
  using pricing_inference::ScoreMock;

  PredictInput valid{"PA", "purchase", 100.0, 9};
  PredictOutput valid_output = ScoreMock(valid);
  if (valid_output.status != "ok") {
    std::cerr << "expected ok status for valid payload" << std::endl;
    return 1;
  }
  const double expected = 100.0 + (std::sqrt(9.0) * 5.0);
  if (std::fabs(valid_output.predicted_price - expected) > 0.00001) {
    std::cerr << "unexpected predicted price" << std::endl;
    return 1;
  }

  PredictInput invalid_product{"", "view", 100.0, 1};
  PredictOutput invalid_product_output = ScoreMock(invalid_product);
  if (invalid_product_output.status == "ok") {
    std::cerr << "expected error status for missing product_id" << std::endl;
    return 1;
  }

  PredictInput invalid_event{"PA", "click", 100.0, 1};
  PredictOutput invalid_event_output = ScoreMock(invalid_event);
  if (invalid_event_output.status == "ok") {
    std::cerr << "expected error status for invalid event_type" << std::endl;
    return 1;
  }

  PredictInput invalid_price{"PA", "view", 0.0, 1};
  PredictOutput invalid_price_output = ScoreMock(invalid_price);
  if (invalid_price_output.status == "ok") {
    std::cerr << "expected error status for invalid event_price" << std::endl;
    return 1;
  }

  PredictInput invalid_demand{"PA", "view", 90.0, -1};
  PredictOutput invalid_demand_output = ScoreMock(invalid_demand);
  if (invalid_demand_output.status == "ok") {
    std::cerr << "expected error status for invalid demand_after_event" << std::endl;
    return 1;
  }

  return 0;
}
