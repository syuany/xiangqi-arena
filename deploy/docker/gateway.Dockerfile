# Multi-stage Dockerfile for Go Gateway + Vue 3 H5 Frontend + PikaJieQi UCI AI
# Build context: repository root (.)

# 1. Build Vue 3 + TypeScript H5 frontend
FROM node:22-alpine AS web-builder
WORKDIR /web
COPY web-client/package.json web-client/package-lock.json ./
RUN npm ci
COPY web-client/ ./
RUN npm run build

# 2. Build PikaJieQi standalone UCI AI binary (zero external NNUE file required)
FROM ubuntu:24.04 AS ai-builder
ARG PIKAFISH_ARCH=x86-64-modern
ENV DEBIAN_FRONTEND=noninteractive
RUN apt-get update && apt-get install -y --no-install-recommends \
    build-essential \
    git \
    ca-certificates \
  && rm -rf /var/lib/apt/lists/*
WORKDIR /ai
RUN git clone --branch jieqi_old https://github.com/official-pikafish/Pikafish.git pikafish-jieqi && \
    git -C pikafish-jieqi checkout --quiet 23b9466c && \
    make -C pikafish-jieqi/src build ARCH="${PIKAFISH_ARCH}" -j"$(nproc)" && \
    strip pikafish-jieqi/src/PikaJieQi

# 3. Generate Go gRPC stubs & compile Go Gateway (-tags grpcproto) + loadtest CLI
FROM golang:1.25-bookworm AS go-builder
ENV DEBIAN_FRONTEND=noninteractive
RUN apt-get update && apt-get install -y --no-install-recommends \
    protobuf-compiler \
  && rm -rf /var/lib/apt/lists/* && \
  go install google.golang.org/protobuf/cmd/protoc-gen-go@latest && \
  go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest

WORKDIR /src
COPY server-go/go.mod server-go/go.sum ./server-go/
RUN cd server-go && go mod download

COPY proto/ ./proto/
RUN mkdir -p server-go/gen && \
    protoc -I proto \
      --go_out=server-go --go_opt=module=xiangqi-arena \
      --go-grpc_out=server-go --go-grpc_opt=module=xiangqi-arena \
      common/types.proto \
      client/envelope.proto \
      client/lobby.proto \
      client/battle.proto \
      client/shop.proto \
      internal/battle_service.proto

COPY server-go/ ./server-go/
RUN cd server-go && \
    CGO_ENABLED=0 go build -tags grpcproto -ldflags="-s -w" -o /out/gateway ./cmd/gateway && \
    CGO_ENABLED=0 go build -ldflags="-s -w" -o /out/loadtest ./tools/loadtest

# 4. Minimal production runtime image
FROM ubuntu:24.04 AS runtime
ENV DEBIAN_FRONTEND=noninteractive
RUN apt-get update && apt-get install -y --no-install-recommends \
    ca-certificates \
    curl \
    libstdc++6 \
  && rm -rf /var/lib/apt/lists/* && \
  mkdir -p /var/lib/xiangqi/data /var/lib/xiangqi/replays /srv/web-client/dist

COPY --from=go-builder /out/gateway /usr/local/bin/gateway
COPY --from=go-builder /out/loadtest /usr/local/bin/loadtest
COPY --from=ai-builder /ai/pikafish-jieqi/src/PikaJieQi /usr/local/bin/PikaJieQi
COPY --from=web-builder /web/dist /srv/web-client/dist

ENV GATEWAY_ADDR=:8080 \
    BATTLE_BACKEND=grpc \
    BATTLE_GRPC_ADDR=battle:50051 \
    AI_BACKEND=pikafish \
    PIKAFISH_BIN=/usr/local/bin/PikaJieQi \
    STATIC_DIR=/srv/web-client/dist \
    DATA_DIR=/var/lib/xiangqi/data \
    REPLAY_DIR=/var/lib/xiangqi/replays

EXPOSE 8080

HEALTHCHECK --interval=10s --timeout=3s --start-period=15s --retries=3 \
  CMD curl -fsS http://127.0.0.1:8080/healthz || exit 1

ENTRYPOINT ["/usr/local/bin/gateway"]
