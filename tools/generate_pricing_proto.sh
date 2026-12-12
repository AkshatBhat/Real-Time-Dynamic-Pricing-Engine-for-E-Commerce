#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PROTO_DIR="${ROOT_DIR}/proto"
PROTO_FILE="${PROTO_DIR}/pricing_inference.proto"
CPP_OUT_DIR="${ROOT_DIR}/cpp-inference/generated"

if [[ ! -f "${PROTO_FILE}" ]]; then
  echo "Proto file not found: ${PROTO_FILE}" >&2
  exit 1
fi

if ! command -v protoc >/dev/null 2>&1; then
  echo "Missing protoc. Install protobuf compiler first." >&2
  exit 1
fi

if ! command -v grpc_cpp_plugin >/dev/null 2>&1; then
  echo "Missing grpc_cpp_plugin. Install gRPC C++ plugin first." >&2
  exit 1
fi

mkdir -p "${CPP_OUT_DIR}"

protoc \
  --proto_path="${PROTO_DIR}" \
  --cpp_out="${CPP_OUT_DIR}" \
  --grpc_out="${CPP_OUT_DIR}" \
  --plugin=protoc-gen-grpc="$(command -v grpc_cpp_plugin)" \
  "${PROTO_FILE}"

echo "Generated C++ protobuf/gRPC files under ${CPP_OUT_DIR}"
