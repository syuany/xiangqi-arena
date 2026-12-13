# Multi-stage Dockerfile for C++20 Battle Server (gRPC + epoll/timerfd timing wheel)
# Build context: repository root (.)

FROM ubuntu:24.04 AS builder

ENV DEBIAN_FRONTEND=noninteractive

RUN apt-get update && apt-get install -y --no-install-recommends \
    build-essential \
    cmake \
    ninja-build \
    pkg-config \
    protobuf-compiler \
    protobuf-compiler-grpc \
    libprotobuf-dev \
    libgrpc++-dev \
    nlohmann-json3-dev \
    libspdlog-dev \
    ca-certificates \
  && rm -rf /var/lib/apt/lists/*

WORKDIR /src

# 1. Generate C++ Protobuf & gRPC stubs from proto/
COPY proto/ ./proto/
RUN mkdir -p server-cpp/gen && \
    protoc -I proto \
      --cpp_out=server-cpp/gen \
      --grpc_out=server-cpp/gen \
      --plugin=protoc-gen-grpc="$(command -v grpc_cpp_plugin)" \
      common/types.proto \
      client/envelope.proto \
      client/lobby.proto \
      client/battle.proto \
      client/shop.proto \
      internal/battle_service.proto

# 2. Build Release battle_server
COPY server-cpp/ ./server-cpp/
RUN cmake -S server-cpp -B server-cpp/build -G Ninja \
      -DCMAKE_BUILD_TYPE=Release \
      -DENABLE_GRPC=ON \
      -DBUILD_TESTING=OFF && \
    cmake --build server-cpp/build --target battle_server -j"$(nproc)" && \
    strip server-cpp/build/battle_server

# -----------------------------------------------------------------------------
FROM ubuntu:24.04 AS runtime

ENV DEBIAN_FRONTEND=noninteractive

RUN apt-get update && apt-get install -y --no-install-recommends \
    libgrpc++1.51t64 \
    libprotobuf32t64 \
    libfmt9 \
    ca-certificates \
  && rm -rf /var/lib/apt/lists/*

COPY --from=builder /src/server-cpp/build/battle_server /usr/local/bin/battle_server

EXPOSE 50051

ENTRYPOINT ["/usr/local/bin/battle_server"]
