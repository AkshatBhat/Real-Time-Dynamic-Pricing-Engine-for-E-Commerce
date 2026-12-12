#include <cstdlib>
#include <iostream>
#include <memory>
#include <string>

#include <grpcpp/grpcpp.h>

#include "pricing_service.h"

int main() {
  const char *env_addr = std::getenv("INFERENCE_GRPC_LISTEN_ADDR");
  const std::string listen_addr =
      (env_addr == nullptr || std::string(env_addr).empty()) ? "0.0.0.0:50051" : std::string(env_addr);

  pricing_inference::PricingInferenceServiceImpl service;

  grpc::ServerBuilder builder;
  builder.AddListeningPort(listen_addr, grpc::InsecureServerCredentials());
  builder.RegisterService(&service);

  std::unique_ptr<grpc::Server> server(builder.BuildAndStart());
  if (!server) {
    std::cerr << "Failed to start C++ inference server on " << listen_addr << std::endl;
    return 1;
  }

  std::cout << "C++ inference gRPC server listening on " << listen_addr << std::endl;
  server->Wait();
  return 0;
}
