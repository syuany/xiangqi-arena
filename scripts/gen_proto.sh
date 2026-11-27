#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PROTO_DIR="${ROOT_DIR}/proto"
GO_OUT="${ROOT_DIR}/server-go/gen"
CPP_OUT="${ROOT_DIR}/server-cpp/gen"

mkdir -p "${GO_OUT}" "${CPP_OUT}"

PROTO_FILES=(
  "common/types.proto"
  "client/envelope.proto"
  "client/lobby.proto"
  "client/battle.proto"
  "client/shop.proto"
  "internal/battle_service.proto"
  "internal/ai_service.proto"
)

echo "[proto] Generating Go protobuf & gRPC stubs -> ${GO_OUT}"
rm -rf "${GO_OUT}"
mkdir -p "${GO_OUT}"
protoc \
  -I "${PROTO_DIR}" \
  --go_out="${ROOT_DIR}/server-go" --go_opt=module=xiangqi-arena \
  --go-grpc_out="${ROOT_DIR}/server-go" --go-grpc_opt=module=xiangqi-arena \
  "${PROTO_FILES[@]}"

GRPC_CPP_PLUGIN="$(command -v grpc_cpp_plugin || true)"
if [[ -z "${GRPC_CPP_PLUGIN}" ]]; then
  echo "[proto] ERROR: grpc_cpp_plugin not found. Run ./scripts/dev_linux_deps.sh on Ubuntu/WSL."
  exit 1
fi

echo "[proto] Generating C++ protobuf & gRPC stubs -> ${CPP_OUT}"
protoc \
  -I "${PROTO_DIR}" \
  --cpp_out="${CPP_OUT}" \
  --grpc_out="${CPP_OUT}" \
  --plugin="protoc-gen-grpc=${GRPC_CPP_PLUGIN}" \
  "${PROTO_FILES[@]}"

echo "[proto] Done."
