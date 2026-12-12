#include <cstdlib>
#include <fstream>
#include <iostream>
#include <memory>
#include <regex>
#include <sstream>
#include <string>

#include <grpcpp/grpcpp.h>

#include "pricing_service.h"
#ifdef PRICING_HAVE_ONNXRUNTIME
#include "model.h"
#endif

namespace {

std::string EnvOr(const char *name, const std::string &fallback) {
  const char *value = std::getenv(name);
  return (value == nullptr || std::string(value).empty()) ? fallback : std::string(value);
}

// Reads "model_version" from model_meta.json next to the model, if present.
std::string ReadModelVersion(const std::string &model_path) {
  const auto slash = model_path.find_last_of('/');
  const std::string meta_path =
      (slash == std::string::npos ? std::string(".") : model_path.substr(0, slash)) + "/model_meta.json";
  std::ifstream meta(meta_path);
  if (!meta) {
    return "onnx-unknown";
  }
  std::stringstream buffer;
  buffer << meta.rdbuf();
  std::smatch match;
  const std::string text = buffer.str();
  if (std::regex_search(text, match, std::regex("\"model_version\"\\s*:\\s*\"([^\"]+)\""))) {
    return match[1];
  }
  return "onnx-unknown";
}

}  // namespace

int main() {
  const std::string listen_addr = EnvOr("INFERENCE_GRPC_LISTEN_ADDR", "0.0.0.0:50051");
  const std::string model_path = EnvOr("PRICING_MODEL_PATH", "model/pricing_model.onnx");
  const bool model_required = EnvOr("PRICING_MODEL_REQUIRED", "0") == "1";

  std::unique_ptr<pricing_inference::PricingInferenceServiceImpl> service;
#ifdef PRICING_HAVE_ONNXRUNTIME
  std::string error;
  std::shared_ptr<const pricing_inference::PricingModel> model = pricing_inference::PricingModel::Load(model_path, &error);
  if (model) {
    const std::string version = ReadModelVersion(model_path);
    std::cout << "Loaded pricing model " << version << " from " << model_path << std::endl;
    service = std::make_unique<pricing_inference::PricingInferenceServiceImpl>(model, version);
  } else {
    std::cerr << "Could not load pricing model from " << model_path << ": " << error << std::endl;
    if (model_required) {
      return 1;
    }
    std::cerr << "Falling back to mock-parity-v1 formula scorer" << std::endl;
  }
#else
  if (model_required) {
    std::cerr << "PRICING_MODEL_REQUIRED=1 but this build has no ONNX Runtime support" << std::endl;
    return 1;
  }
  std::cout << "Built without ONNX Runtime; using mock-parity-v1 formula scorer" << std::endl;
#endif
  if (!service) {
    service = std::make_unique<pricing_inference::PricingInferenceServiceImpl>();
  }

  grpc::ServerBuilder builder;
  builder.AddListeningPort(listen_addr, grpc::InsecureServerCredentials());
  builder.RegisterService(service.get());

  std::unique_ptr<grpc::Server> server(builder.BuildAndStart());
  if (!server) {
    std::cerr << "Failed to start C++ inference server on " << listen_addr << std::endl;
    return 1;
  }

  std::cout << "C++ inference gRPC server listening on " << listen_addr << " (model_version="
            << service->model_version() << ")" << std::endl;
  server->Wait();
  return 0;
}
