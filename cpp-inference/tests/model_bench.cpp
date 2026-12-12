// Latency benchmark for one pricing decision (46 candidate prices scored in one
// ONNX Runtime batch + revenue argmax). Usage: cpp-inference-model-bench <model_dir> [iterations]

#include <algorithm>
#include <chrono>
#include <iostream>
#include <string>
#include <vector>

#include "model.h"

int main(int argc, char **argv) {
  const std::string dir = argc > 1 ? argv[1] : "model";
  const int iterations = argc > 2 ? std::stoi(argv[2]) : 20000;
  std::string error;
  auto model = pricing_inference::PricingModel::Load(dir + "/pricing_model.onnx", &error);
  if (!model) {
    std::cerr << "load model: " << error << std::endl;
    return 1;
  }

  const char *types[] = {"view", "cart", "purchase"};
  std::vector<double> micros;
  micros.reserve(iterations);
  for (int i = 0; i < iterations + 500; ++i) {
    pricing_inference::PredictInput input{"PA", types[i % 3], 299.0, (i * 37) % 4000, 1700000000000LL + i * 1000LL};
    const auto start = std::chrono::steady_clock::now();
    const auto out = pricing_inference::ScoreWithModel(input, *model);
    const auto end = std::chrono::steady_clock::now();
    if (out.status != "ok") {
      std::cerr << "unexpected status: " << out.error_message << std::endl;
      return 1;
    }
    if (i >= 500) {  // skip warm-up
      micros.push_back(std::chrono::duration<double, std::micro>(end - start).count());
    }
  }
  std::sort(micros.begin(), micros.end());
  auto pct = [&](double q) { return micros[static_cast<size_t>((micros.size() - 1) * q)]; };
  std::cout << "pricing decisions=" << micros.size() << " (46 candidates each)"
            << " p50=" << pct(0.50) << "us p95=" << pct(0.95) << "us p99=" << pct(0.99) << "us max=" << micros.back()
            << "us" << std::endl;
  return 0;
}
