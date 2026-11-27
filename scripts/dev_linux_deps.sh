#!/usr/bin/env bash
#
# Installs C++20, CMake, Protobuf, gRPC, Valgrind, and Go protoc plugins on
# Ubuntu 22.04/24.04 (including WSL2).
# Conforms to Google Shell Style Guide (docs/styleguide/shellguide.md).

set -euo pipefail

readonly APT_PACKAGES=(
  "build-essential"
  "cmake"
  "ninja-build"
  "pkg-config"
  "clang-format"
  "protobuf-compiler"
  "protobuf-compiler-grpc"
  "libprotobuf-dev"
  "libgrpc++-dev"
  "valgrind"
  "linux-tools-common"
)

err() {
  echo "[deps] ERROR: $*" >&2
}

main() {
  echo "[deps] Installing C++20, CMake, clang-format, Protobuf, gRPC & tools..."
  sudo apt-get update
  sudo apt-get install -y "${APT_PACKAGES[@]}"

  if ! command -v go >/dev/null 2>&1; then
    err "go not found in PATH; install Go 1.24+ before installing protoc plugins."
    exit 1
  fi

  echo "[deps] Installing Go protobuf & gRPC protoc plugins..."
  go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
  go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest

  echo "[deps] Done! Ensure \$HOME/go/bin is in PATH, then run: make proto"
}

main "$@"
