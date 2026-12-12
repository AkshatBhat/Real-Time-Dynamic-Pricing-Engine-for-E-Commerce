FROM ubuntu:24.04

RUN apt-get update && \
    DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
      build-essential \
      cmake \
      pkg-config \
      protobuf-compiler \
      protobuf-compiler-grpc \
      libprotobuf-dev \
      libgrpc++-dev && \
    rm -rf /var/lib/apt/lists/*

WORKDIR /app
COPY proto ./proto
COPY cpp-inference ./cpp-inference

RUN cmake -S cpp-inference -B cpp-inference/build && \
    cmake --build cpp-inference/build --target cpp-inference

EXPOSE 50051
ENV INFERENCE_GRPC_LISTEN_ADDR=0.0.0.0:50051
CMD ["/app/cpp-inference/build/cpp-inference"]
