#!/usr/bin/env bash
#
# Generates Go and C++ Protobuf/gRPC stubs from proto/ definitions.
# Conforms to Google Shell Style Guide (docs/styleguide/shellguide.md).

set -euo pipefail

readonly ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
readonly PROTO_DIR="${ROOT_DIR}/proto"
readonly GO_OUT="${ROOT_DIR}/server-go/gen"
readonly CPP_OUT="${ROOT_DIR}/server-cpp/gen"

readonly PROTO_FILES=(
  "common/types.proto"
  "client/envelope.proto"
  "client/lobby.proto"
  "client/battle.proto"
  "client/shop.proto"
  "internal/battle_service.proto"
  "internal/ai_service.proto"
)

err() {
  echo "[proto] ERROR: $*" >&2
}

main() {
  local grpc_cpp_plugin

  mkdir -p "${GO_OUT}" "${CPP_OUT}"

  echo "[proto] Generating Go protobuf & gRPC stubs -> ${GO_OUT}"
  rm -rf "${GO_OUT}"
  mkdir -p "${GO_OUT}"
  protoc \
    -I "${PROTO_DIR}" \
    --go_out="${ROOT_DIR}/server-go" --go_opt=module=xiangqi-arena \
    --go-grpc_out="${ROOT_DIR}/server-go" --go-grpc_opt=module=xiangqi-arena \
    "${PROTO_FILES[@]}"

  grpc_cpp_plugin="$(command -v grpc_cpp_plugin || true)"
  if [[ -z "${grpc_cpp_plugin}" ]]; then
    err "grpc_cpp_plugin not found. Run ./scripts/dev_linux_deps.sh on Ubuntu/WSL."
    exit 1
  fi

  echo "[proto] Generating C++ protobuf & gRPC stubs -> ${CPP_OUT}"
  protoc \
    -I "${PROTO_DIR}" \
    --cpp_out="${CPP_OUT}" \
    --grpc_out="${CPP_OUT}" \
    --plugin="protoc-gen-grpc=${grpc_cpp_plugin}" \
    "${PROTO_FILES[@]}"

  echo "[proto] Done."
}

main "$@"
