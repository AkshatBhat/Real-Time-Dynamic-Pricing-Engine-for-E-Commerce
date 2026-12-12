FROM ubuntu:24.04

ARG TARGETARCH
ARG ONNXRUNTIME_VERSION=1.20.1

RUN apt-get update && \
    DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
      build-essential \
      ca-certificates \
      cmake \
      curl \
      pkg-config \
      protobuf-compiler \
      protobuf-compiler-grpc \
      libprotobuf-dev \
      libgrpc++-dev && \
    rm -rf /var/lib/apt/lists/*

# ONNX Runtime C++ (prebuilt release from github.com/microsoft/onnxruntime).
RUN case "${TARGETARCH:-$(dpkg --print-architecture)}" in \
      arm64) ORT_ARCH=aarch64 ;; \
      amd64) ORT_ARCH=x64 ;; \
      *) echo "unsupported arch ${TARGETARCH}" >&2; exit 1 ;; \
    esac && \
    curl -fsSL "https://github.com/microsoft/onnxruntime/releases/download/v${ONNXRUNTIME_VERSION}/onnxruntime-linux-${ORT_ARCH}-${ONNXRUNTIME_VERSION}.tgz" \
      | tar -xz -C /opt && \
    mv /opt/onnxruntime-linux-${ORT_ARCH}-${ONNXRUNTIME_VERSION} /opt/onnxruntime
ENV ONNXRUNTIME_ROOT=/opt/onnxruntime
ENV LD_LIBRARY_PATH=/opt/onnxruntime/lib

WORKDIR /app
COPY proto ./proto
COPY cpp-inference ./cpp-inference

RUN cmake -S cpp-inference -B cpp-inference/build && \
    cmake --build cpp-inference/build --target cpp-inference

EXPOSE 50051
ENV INFERENCE_GRPC_LISTEN_ADDR=0.0.0.0:50051
ENV PRICING_MODEL_PATH=/app/cpp-inference/model/pricing_model.onnx
CMD ["/app/cpp-inference/build/cpp-inference"]
