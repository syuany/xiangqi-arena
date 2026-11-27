#!/usr/bin/env bash
set -euo pipefail

# Ubuntu 22.04 / 24.04 (含 WSL2) 开发与压测依赖安装脚本
echo "[deps] Installing C++20, CMake, Protobuf, gRPC, Valgrind & perf tools..."
sudo apt-get update
sudo apt-get install -y \
  build-essential \
  cmake \
  ninja-build \
  pkg-config \
  protobuf-compiler \
  protobuf-compiler-grpc \
  libprotobuf-dev \
  libgrpc++-dev \
  valgrind \
  linux-tools-common

echo "[deps] Installing Go protobuf & gRPC protoc plugins..."
go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest

echo "[deps] Done! Make sure \$HOME/go/bin is in your PATH, then run: make proto"
