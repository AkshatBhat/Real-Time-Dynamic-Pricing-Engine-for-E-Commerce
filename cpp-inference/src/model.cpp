#include "model.h"

#include <cmath>
#include <ctime>
#include <stdexcept>

namespace pricing_inference {

namespace {

Ort::SessionOptions MakeSessionOptions() {
  Ort::SessionOptions options;
  // The model is tiny; parallelism comes from concurrent gRPC calls, not intra-op threads.
  options.SetIntraOpNumThreads(1);
  options.SetInterOpNumThreads(1);
  options.SetGraphOptimizationLevel(GraphOptimizationLevel::ORT_ENABLE_ALL);
  return options;
}

int HourUTC(int64_t timestamp_ms) {
  std::time_t seconds = timestamp_ms > 0 ? static_cast<std::time_t>(timestamp_ms / 1000) : std::time(nullptr);
  std::tm utc{};
  gmtime_r(&seconds, &utc);
  return utc.tm_hour;
}

}  // namespace

PricingModel::PricingModel(const std::string &onnx_path)
    : env_(ORT_LOGGING_LEVEL_WARNING, "pricing-model"),
      session_(env_, onnx_path.c_str(), MakeSessionOptions()) {
  Ort::AllocatorWithDefaultOptions allocator;
  if (session_.GetInputCount() != 1) {
    throw std::runtime_error("model must have exactly one input");
  }
  input_name_ = session_.GetInputNameAllocated(0, allocator).get();

  // LightGBM classifiers exported with zipmap=False have outputs [label, probabilities].
  for (size_t i = 0; i < session_.GetOutputCount(); ++i) {
    std::string name = session_.GetOutputNameAllocated(i, allocator).get();
    if (name == "probabilities") {
      probability_output_name_ = name;
    }
  }
  if (probability_output_name_.empty()) {
    throw std::runtime_error("model has no 'probabilities' output");
  }
}

std::unique_ptr<PricingModel> PricingModel::Load(const std::string &onnx_path, std::string *error) {
  try {
    return std::unique_ptr<PricingModel>(new PricingModel(onnx_path));
  } catch (const std::exception &e) {
    if (error != nullptr) {
      *error = e.what();
    }
    return nullptr;
  }
}

std::vector<float> PricingModel::PredictProba(const std::vector<FeatureRow> &rows) const {
  if (rows.empty()) {
    return {};
  }
  std::vector<float> flat;
  flat.reserve(rows.size() * kNumFeatures);
  for (const auto &row : rows) {
    flat.insert(flat.end(), row.begin(), row.end());
  }

  const std::array<int64_t, 2> shape{static_cast<int64_t>(rows.size()), static_cast<int64_t>(kNumFeatures)};
  Ort::MemoryInfo memory = Ort::MemoryInfo::CreateCpu(OrtArenaAllocator, OrtMemTypeDefault);
  Ort::Value input = Ort::Value::CreateTensor<float>(memory, flat.data(), flat.size(), shape.data(), shape.size());

  const char *input_names[] = {input_name_.c_str()};
  const char *output_names[] = {probability_output_name_.c_str()};
  auto outputs = session_.Run(Ort::RunOptions{nullptr}, input_names, &input, 1, output_names, 1);

  const float *probs = outputs[0].GetTensorData<float>();  // shape [n, 2]
  std::vector<float> positive(rows.size());
  for (size_t i = 0; i < rows.size(); ++i) {
    positive[i] = probs[i * 2 + 1];
  }
  return positive;
}

FeatureRow BuildFeatures(const PredictInput &input, double price_ratio) {
  const bool high_intent = input.event_type == "cart" || input.event_type == "purchase";
  return FeatureRow{
      static_cast<float>(price_ratio),
      static_cast<float>(std::log1p(static_cast<double>(input.demand_after_event))),
      high_intent ? 1.0f : 0.0f,
      static_cast<float>(HourUTC(input.event_timestamp_ms)),
  };
}

PredictOutput ScoreWithModel(const PredictInput &input, const PricingModel &model, const PricePolicy &policy) {
  PredictOutput output{};
  output.error_message = ValidateInput(input);
  if (!output.error_message.empty()) {
    output.status = "error";
    return output;
  }

  std::vector<double> ratios;
  for (double r = policy.min_ratio; r <= policy.max_ratio + 1e-9; r += policy.step) {
    ratios.push_back(std::round(r * 1000.0) / 1000.0);
  }
  std::vector<FeatureRow> rows;
  rows.reserve(ratios.size());
  for (double r : ratios) {
    rows.push_back(BuildFeatures(input, r));
  }

  std::vector<float> probs;
  try {
    probs = model.PredictProba(rows);
  } catch (const std::exception &e) {
    output.status = "error";
    output.error_message = std::string("model inference failed: ") + e.what();
    return output;
  }

  // Highest expected revenue wins; on (near) ties prefer the price closest to base.
  size_t best = 0;
  double best_revenue = -1.0;
  for (size_t i = 0; i < ratios.size(); ++i) {
    const double revenue = input.event_price * ratios[i] * probs[i];
    const bool better = revenue > best_revenue * (1.0 + 1e-9);
    const bool tie_closer = std::fabs(revenue - best_revenue) <= best_revenue * 1e-9 &&
                            std::fabs(ratios[i] - 1.0) < std::fabs(ratios[best] - 1.0);
    if (better || tie_closer) {
      best = i;
      best_revenue = revenue;
    }
  }

  output.predicted_price = std::round(input.event_price * ratios[best] * 100.0) / 100.0;
  output.purchase_probability = probs[best];
  output.status = "ok";
  return output;
}

}  // namespace pricing_inference
