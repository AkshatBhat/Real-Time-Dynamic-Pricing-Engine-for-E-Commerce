#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
BUILD_DIR="${ROOT_DIR}/cpp-inference/build"

cmake -S "${ROOT_DIR}/cpp-inference" -B "${BUILD_DIR}"
cmake --build "${BUILD_DIR}" --target cpp-inference

echo "Built cpp-inference binary at ${BUILD_DIR}/cpp-inference"
