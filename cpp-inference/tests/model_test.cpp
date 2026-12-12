// Checks the C++ ONNX Runtime path against the Python-trained model:
//  1. probabilities match the vectors exported by ml/train.py (parity),
//  2. P(buy) never rises when the price rises (monotone constraint survived export),
//  3. the price policy stays inside its guardrails.
// Usage: cpp-inference-model-test <model_dir>

#include <cmath>
#include <fstream>
#include <iostream>
#include <sstream>
#include <string>
#include <vector>

#include "model.h"

using pricing_inference::FeatureRow;
using pricing_inference::PredictInput;
using pricing_inference::PricePolicy;
using pricing_inference::PricingModel;

namespace {

int failures = 0;

void Check(bool ok, const std::string &what) {
  if (!ok) {
    std::cerr << "FAIL: " << what << std::endl;
    ++failures;
  }
}

}  // namespace

int main(int argc, char **argv) {
  const std::string dir = argc > 1 ? argv[1] : "model";
  std::string error;
  auto model = PricingModel::Load(dir + "/pricing_model.onnx", &error);
  if (!model) {
    std::cerr << "FAIL: load model: " << error << std::endl;
    return 1;
  }

  // 1. Parity with Python.
  std::ifstream csv(dir + "/parity_vectors.csv");
  std::string line;
  std::getline(csv, line);  // header
  std::vector<FeatureRow> rows;
  std::vector<double> expected;
  while (std::getline(csv, line)) {
    std::stringstream ss(line);
    std::string cell;
    FeatureRow row{};
    for (size_t i = 0; i < row.size(); ++i) {
      std::getline(ss, cell, ',');
      row[i] = std::stof(cell);
    }
    std::getline(ss, cell, ',');
    rows.push_back(row);
    expected.push_back(std::stod(cell));
  }
  Check(!rows.empty(), "parity_vectors.csv has rows");
  const auto probs = model->PredictProba(rows);
  double max_diff = 0.0;
  for (size_t i = 0; i < rows.size(); ++i) {
    max_diff = std::max(max_diff, std::fabs(probs[i] - expected[i]));
  }
  Check(max_diff < 1e-5, "C++ probabilities match Python (max diff " + std::to_string(max_diff) + ")");

  // 2. Monotone in price.
  for (float demand : {1.0f, 20.0f, 500.0f}) {
    std::vector<FeatureRow> sweep;
    for (float r = 0.5f; r <= 2.0f; r += 0.05f) {
      sweep.push_back(FeatureRow{r, std::log1p(demand), 0.0f, 14.0f});
    }
    const auto p = model->PredictProba(sweep);
    for (size_t i = 1; i < p.size(); ++i) {
      Check(p[i] <= p[i - 1] + 1e-7f, "P(buy) must not rise with price (demand " + std::to_string(demand) + ")");
    }
  }

  // 3. Policy guardrails.
  PricePolicy policy;
  for (long long demand : {0LL, 5LL, 50LL, 5000LL}) {
    for (const char *type : {"view", "cart", "purchase"}) {
      PredictInput input{"PA", type, 299.0, demand, 1700000000000LL};
      const auto out = pricing_inference::ScoreWithModel(input, *model, policy);
      Check(out.status == "ok", "policy returns ok");
      Check(out.predicted_price >= 299.0 * policy.min_ratio - 0.01 &&
                out.predicted_price <= 299.0 * policy.max_ratio + 0.01,
            "price within guardrails");
      Check(out.purchase_probability > 0.0 && out.purchase_probability < 1.0, "probability in (0,1)");
    }
  }
  PredictInput bad{"", "view", 299.0, 1};
  Check(pricing_inference::ScoreWithModel(bad, *model, policy).status == "error", "invalid input rejected");

  if (failures == 0) {
    std::cout << "model test passed: parity max diff " << max_diff << " over " << rows.size() << " vectors" << std::endl;
  }
  return failures == 0 ? 0 : 1;
}
