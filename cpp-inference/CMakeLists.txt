cmake_minimum_required(VERSION 3.20)
project(cpp_inference LANGUAGES CXX)

set(CMAKE_CXX_STANDARD 17)
set(CMAKE_CXX_STANDARD_REQUIRED ON)
set(CMAKE_CXX_EXTENSIONS OFF)

find_package(Protobuf REQUIRED)
find_package(gRPC REQUIRED)

set(PROTO_DIR ${CMAKE_CURRENT_SOURCE_DIR}/../proto)
set(PROTO_FILE ${PROTO_DIR}/pricing_inference.proto)
set(GENERATED_DIR ${CMAKE_CURRENT_SOURCE_DIR}/generated)

get_target_property(PROTOC_EXECUTABLE protobuf::protoc IMPORTED_LOCATION)
get_target_property(GRPC_CPP_PLUGIN_EXECUTABLE gRPC::grpc_cpp_plugin IMPORTED_LOCATION)

# Distro packages (e.g. Ubuntu) often set only config-specific IMPORTED_LOCATION_*,
# so fall back to searching PATH.
if(NOT PROTOC_EXECUTABLE)
  find_program(PROTOC_EXECUTABLE protoc)
endif()
if(NOT GRPC_CPP_PLUGIN_EXECUTABLE)
  find_program(GRPC_CPP_PLUGIN_EXECUTABLE grpc_cpp_plugin)
endif()

if(NOT PROTOC_EXECUTABLE)
  message(FATAL_ERROR "Unable to resolve protobuf::protoc executable")
endif()
if(NOT GRPC_CPP_PLUGIN_EXECUTABLE)
  message(FATAL_ERROR "Unable to resolve gRPC C++ plugin executable")
endif()

set(GENERATED_SRCS
  ${GENERATED_DIR}/pricing_inference.pb.cc
  ${GENERATED_DIR}/pricing_inference.grpc.pb.cc
)
set(GENERATED_HDRS
  ${GENERATED_DIR}/pricing_inference.pb.h
  ${GENERATED_DIR}/pricing_inference.grpc.pb.h
)

add_custom_command(
  OUTPUT ${GENERATED_SRCS} ${GENERATED_HDRS}
  COMMAND ${CMAKE_COMMAND} -E make_directory ${GENERATED_DIR}
  COMMAND ${PROTOC_EXECUTABLE}
  ARGS
    --proto_path=${PROTO_DIR}
    --cpp_out=${GENERATED_DIR}
    --grpc_out=${GENERATED_DIR}
    --plugin=protoc-gen-grpc=${GRPC_CPP_PLUGIN_EXECUTABLE}
    ${PROTO_FILE}
  DEPENDS ${PROTO_FILE}
  COMMENT "Generating gRPC/protobuf C++ sources from proto/pricing_inference.proto"
  VERBATIM
)

add_library(pricing_inference_proto STATIC ${GENERATED_SRCS} ${GENERATED_HDRS})
target_link_libraries(pricing_inference_proto PUBLIC gRPC::grpc++ protobuf::libprotobuf)
target_include_directories(pricing_inference_proto PUBLIC ${GENERATED_DIR})

add_library(pricing_inference_core STATIC
  src/scorer.cpp
  src/pricing_service.cpp
)
target_include_directories(pricing_inference_core PUBLIC src ${GENERATED_DIR})
target_link_libraries(pricing_inference_core PUBLIC pricing_inference_proto)

add_executable(cpp-inference src/main.cpp)
target_link_libraries(cpp-inference PRIVATE pricing_inference_core)

enable_testing()

add_executable(cpp-inference-scorer-test tests/scorer_test.cpp src/scorer.cpp)
target_include_directories(cpp-inference-scorer-test PRIVATE src)
add_test(NAME cpp_inference_scorer_test COMMAND cpp-inference-scorer-test)

add_executable(cpp-inference-service-test tests/service_test.cpp src/scorer.cpp src/pricing_service.cpp)
target_include_directories(cpp-inference-service-test PRIVATE src ${GENERATED_DIR})
target_link_libraries(cpp-inference-service-test PRIVATE pricing_inference_proto)
add_test(NAME cpp_inference_service_test COMMAND cpp-inference-service-test)
