.PHONY: help proto fmt lint build-go build-cpp test-cpp test-go infra-up infra-down clean

BUILD_TYPE ?= Debug
ENABLE_GRPC ?= ON

CPP_FILES := $(shell find server-cpp/common server-cpp/engine server-cpp/battle server-cpp/ai server-cpp/tests -type f \( -name '*.h' -o -name '*.cc' \))

help:
	@echo "Xiangqi Arena - Build, Format & Dev Commands (Linux / WSL)"
	@echo "  make proto        Generate Go & C++ Protobuf/gRPC stubs from proto/"
	@echo "  make fmt          Auto-format C++ (clang-format -style=Google) & Go (gofmt -s)"
	@echo "  make lint         Verify C++ format, Go format/vet, and TypeScript types"
	@echo "  make build-go     Build all Go services & loadtest CLI"
	@echo "  make build-cpp    Configure & build C++20 engine, battle & ai servers"
	@echo "  make test-cpp     Build & run C++ unit tests (with ASan in Debug)"
	@echo "  make test-go      Run Go unit tests with race detector"
	@echo "  make infra-up     Start MySQL, Redis, Prometheus, Grafana via Docker Compose"
	@echo "  make infra-down   Stop Docker Compose services"
	@echo "  make clean        Remove build artifacts"

proto:
	./scripts/gen_proto.sh

fmt:
	clang-format -i $(CPP_FILES)
	cd server-go && gofmt -s -w .

lint:
	clang-format --dry-run --Werror $(CPP_FILES)
	@test -z "$$(cd server-go && gofmt -s -l .)" || (echo "Run 'make fmt' to fix Go formatting"; exit 1)
	cd server-go && go vet ./...
	cd web-client && npx vue-tsc --noEmit

build-go:
	cd server-go && go build -o bin/gateway ./cmd/gateway
	cd server-go && go build -o bin/match ./cmd/match
	cd server-go && go build -o bin/lobby ./cmd/lobby
	cd server-go && go build -o bin/shop ./cmd/shop
	cd server-go && go build -o bin/loadtest ./tools/loadtest

test-go:
	cd server-go && go test -race -v ./...

build-cpp:
	cmake -S server-cpp -B server-cpp/build \
		-DCMAKE_BUILD_TYPE=$(BUILD_TYPE) \
		-DENABLE_GRPC=$(ENABLE_GRPC)
	cmake --build server-cpp/build -j$$(nproc)

test-cpp: build-cpp
	ctest --test-dir server-cpp/build --output-on-failure

infra-up:
	docker compose -f deploy/docker-compose.yml up -d mysql redis prometheus grafana

infra-down:
	docker compose -f deploy/docker-compose.yml down

clean:
	rm -rf server-go/bin server-cpp/build
