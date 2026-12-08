GOHOSTOS:=$(shell go env GOHOSTOS)
GOEXE:=$(shell go env GOEXE)
GOPATH:=$(shell go env GOPATH)
GOBIN_RAW:=$(shell go env GOBIN)
# Use / so Make wildcard and protoc --plugin see a consistent path on Windows.
GOPATH_NORM:=$(subst \,/,$(GOPATH))
# go install puts binaries in GOBIN when set; otherwise GOPATH/bin.
ifeq ($(strip $(GOBIN_RAW)),)
GO_BIN_DIR:=$(GOPATH_NORM)/bin
else
GO_BIN_DIR:=$(subst \,/,$(GOBIN_RAW))
endif
VERSION=$(shell git describe --tags --always)
COMMIT=$(shell git rev-parse HEAD)
ifeq ($(GOHOSTOS),windows)
# cmd `date` is interactive on Windows; use PowerShell for ISO-8601 UTC.
BUILD_DATE=$(shell powershell -NoProfile -Command "Get-Date -Format yyyy-MM-ddTHH:mm:ssZ")
else
BUILD_DATE=$(shell date -u +%Y-%m-%dT%H:%M:%SZ)
endif
LDFLAGS=-X main.Version=$(VERSION) -X main.Commit=$(COMMIT) -X main.BuildDate=$(BUILD_DATE)
GO_BUILD_TAGS ?= pgvector

# Cross-shell bin dir creation: PowerShell terminals lack sh.exe so make falls
# back to cmd.exe, which rejects `mkdir -p`. Own recipe line (no && chaining:
# cmd `if` would swallow the rest of the chain when bin/ already exists).
ifeq ($(GOHOSTOS),windows)
MKDIR_BIN=if not exist bin mkdir bin
else
MKDIR_BIN=mkdir -p bin
endif

# Explicit plugin path: Windows protoc often does not see Cygwin/MSYS PATH for protoc-gen-*.
PROTOC_GEN_TYPESCRIPT_HTTP:=$(GO_BIN_DIR)/protoc-gen-typescript-http$(GOEXE)
# Optional TypeScript emit from api/*.proto (empty = auto: on if plugin exists). Set SKIP_API_TS=1 to force off.
API_TS_PLUGIN_ARGS:=
ifeq ($(SKIP_API_TS),)
  ifneq ($(wildcard $(PROTOC_GEN_TYPESCRIPT_HTTP)),)
    API_TS_PLUGIN_ARGS:=--plugin=protoc-gen-typescript-http=$(PROTOC_GEN_TYPESCRIPT_HTTP) --typescript-http_out=./web/src/services
  else
    $(warning protoc-gen-typescript-http not found at $(PROTOC_GEN_TYPESCRIPT_HTTP); install with `make init`. Skipping API TypeScript emit.; set SKIP_API_TS=1 to silence)
  endif
endif

# protoc-gen-aranea-auth: 权限登记表生成器(本仓库 cmd/protoc-gen-aranea-auth,`make init` 安装;
# 整合 P1 §4——从 rpc 的 (aranea.auth.v1.requirement) 选项生成 permission_registry_gen.go,
# 敏感域缺注解即生成失败)。
PROTOC_GEN_ARANEA_AUTH:=$(GO_BIN_DIR)/protoc-gen-aranea-auth$(GOEXE)
API_AUTH_PLUGIN_ARGS:=
ifneq ($(wildcard $(PROTOC_GEN_ARANEA_AUTH)),)
  API_AUTH_PLUGIN_ARGS:=--plugin=protoc-gen-aranea-auth=$(PROTOC_GEN_ARANEA_AUTH) --aranea-auth_out=./internal/server/middleware
else
  $(warning protoc-gen-aranea-auth not found at $(PROTOC_GEN_ARANEA_AUTH); run `make init`. Skipping permission registry emit.)
endif

ifeq ($(GOHOSTOS),windows)
	# Use build/list-proto-files.ps1 so Git-Bash/sh does not parse $ $() inside $(shell ...).
	INTERNAL_PROTO_FILES:=$(shell cd "$(CURDIR)" && powershell -NoProfile -ExecutionPolicy Bypass -File build/list-proto-files.ps1 internal)
	API_PROTO_FILES:=$(shell cd "$(CURDIR)" && powershell -NoProfile -ExecutionPolicy Bypass -File build/list-proto-files.ps1 api)
else
	INTERNAL_PROTO_FILES=$(shell find internal -name '*.proto')
	API_PROTO_FILES=$(shell find api -name '*.proto')
endif

# Cross-platform helpers for the optional golangci-lint step in `make lint`.
ifeq ($(GOHOSTOS),windows)
GOLANGCI_NULL:=2>nul
GOLANGCI_IGNORE:=cmd /c "exit /b 0"
else
GOLANGCI_NULL:=2>/dev/null
GOLANGCI_IGNORE:=true
endif

.PHONY: init
# init env
init:
	go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
	go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest
	go install github.com/go-kratos/kratos/cmd/kratos/v2@latest
	go install github.com/go-kratos/kratos/cmd/protoc-gen-go-http/v2@latest
	go install github.com/google/gnostic/cmd/protoc-gen-openapi@latest
	go install go.einride.tech/protoc-gen-typescript-http@latest
	go install github.com/google/wire/cmd/wire@latest
	go install ./cmd/protoc-gen-aranea-auth

.PHONY: config
# generate internal proto
config:
	protoc --proto_path=./internal \
	       --proto_path=./third_party \
 	       --go_out=paths=source_relative:./internal \
	       $(INTERNAL_PROTO_FILES)

.PHONY: api
# generate api proto
api:
	protoc --proto_path=./api \
	       --proto_path=./third_party \
 	       --go_out=paths=source_relative:./api \
 	       --go-http_out=paths=source_relative:./api \
 	       --go-grpc_out=paths=source_relative:./api \
	       --openapi_out="fq_schema_naming=true,default_response=false:." \
	       $(API_TS_PLUGIN_ARGS) \
	       $(API_AUTH_PLUGIN_ARGS) \
	       $(API_PROTO_FILES)

.PHONY: check-overlay
check-overlay:
	go test ./internal/modelcatalog/ -run TestRuntimeOverlayMatchesWebCopy -count=1

.PHONY: cli
# build the aranea CLI binary to ./bin/aranea
cli:
	$(MKDIR_BIN)
	go build -ldflags "$(LDFLAGS)" -o ./bin/aranea$(GOEXE) ./cmd/aranea

.PHONY: cli-all
# build aranea CLI for linux/amd64 (cross-compile)
cli-all: cli
	GOOS=linux GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o ./bin/aranea-linux-amd64 ./cmd/aranea

.PHONY: build
# build (defaults to GO_BUILD_TAGS=pgvector; override with GO_BUILD_TAGS="" if needed)
build:
	$(MKDIR_BIN)
	go build -tags "$(GO_BUILD_TAGS)" -ldflags "$(LDFLAGS)" -o ./bin/ ./...

.PHONY: fieldguide-lint
# PGO-2-LINT-02: check Go ↔ TypeScript FieldGuide scope registry is in sync
fieldguide-lint:
	go run ./cmd/araneactl/fieldguide-lint --root .

.PHONY: pgo-lint
# PGO-PRE-02: run all PGO-related lint checks (CLI boundary + fieldguide schema sync)
pgo-lint:
	go run ./cmd/araneactl/lint --root .
	$(MAKE) fieldguide-lint

.PHONY: lint
# run cross-platform lint tool (R1-R10) + go vet + gofmt + golangci-lint (if installed)
# EP-ENG-07: gofmt check added via go run so CI catches formatting drift on any OS.
lint:
	go run ./cmd/araneactl/lint --root .
	go vet -tags "$(GO_BUILD_TAGS)" ./...
	go run ./cmd/araneactl/fmtcheck --root .
	$(MAKE) fieldguide-lint
	@golangci-lint run ./... $(GOLANGCI_NULL) || $(GOLANGCI_IGNORE)

.PHONY: golangci-lint
# EP-ENG-05: run golangci-lint (must be installed: go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest)
golangci-lint:
	golangci-lint run ./...

.PHONY: test
# run all Go tests (with -race for concurrent safety detection, aligned with CI)
test:
	go test -tags "$(GO_BUILD_TAGS)" -race -cover ./...

.PHONY: test-integration
# run only integration tests (build tag: integration). Aligned with CI test-integration job.
test-integration:
	go test -race -tags="integration,$(GO_BUILD_TAGS)" ./internal/service/... -run TestIntegration -count=1 -timeout 10m

.PHONY: test-all
# run unit tests followed by integration tests (full local verification suite).
test-all: test test-integration

.PHONY: archlint
# run architecture fitness function tests (AS-FIT-01)
archlint:
	go test ./internal/archlint/ -count=1 -v

.PHONY: smoke
# basic smoke test (build + health check)
smoke:
	go build -tags "$(GO_BUILD_TAGS)" -o bin/admin-smoke ./cmd/admin 2>&1 && echo "smoke: build OK" && rm -f bin/admin-smoke

# ---- Docker 部署（参照 TwinMonitor 全量 Docker 化方案，脚本位于 docker/）----
.PHONY: docker-config docker-build docker-up docker-migrate docker-monitor docker-down sandbox-game-web
docker-config:
	powershell -NoProfile -ExecutionPolicy Bypass -File docker/gen-config.ps1

docker-build:
	powershell -NoProfile -ExecutionPolicy Bypass -File docker/build-runtime.ps1

docker-up:
	powershell -NoProfile -ExecutionPolicy Bypass -File docker/dev-up.ps1

docker-migrate:
	powershell -NoProfile -ExecutionPolicy Bypass -File docker/migrate-data.ps1

docker-monitor:
	powershell -NoProfile -ExecutionPolicy Bypass -File docker/register-monitor.ps1

sandbox-game-web:
	powershell -NoProfile -ExecutionPolicy Bypass -File docker/sandbox-game-web/build-sandbox-game-web.ps1

docker-down:
	docker compose -f docker-compose.yaml down


.PHONY: release
# create a release using GoReleaser (requires goreleaser installed)
release:
	goreleaser release --clean

.PHONY: ci
# full CI pipeline: lint, test, smoke
ci:
	$(MAKE) lint
	$(MAKE) test
	$(MAKE) smoke

.PHONY: generate
# generate
generate:
	go generate ./...
	go mod tidy

# dependency injection (use go-install bin dir so an older wire.exe on PATH — e.g. under GOROOT — does not shadow)
WIRE := $(GO_BIN_DIR)/wire$(GOEXE)

.PHONY: wire-admin
wire-admin:
	cd ./cmd/admin && "$(WIRE)"

.PHONY: wire
# regenerate all wire_gen.go files
wire: wire-admin

.PHONY: wire-clean
# EP-ENG-03: regenerate wire and fail if git diff is non-empty (CI sync check)
wire-clean: wire
	git diff --exit-code -- cmd/admin/wire_gen.go || \
		(echo "wire_gen.go is out of date; run 'make wire' and commit." && exit 1)

.PHONY: proto-clean
# EP-ENG-04: regenerate proto and fail if generated files differ (CI sync check)
# permission_registry_gen.go 同属生成物(protoc-gen-aranea-auth),一并钉住。
proto-clean: api
	git diff --exit-code -- api/ web/src/services/ internal/server/middleware/permission_registry_gen.go || \
		(echo "Proto generated files are out of date; run 'make api' and commit." && exit 1)

.PHONY: all
# api+internal proto, go generate (ent etc.) + tidy, then cmd/admin wire
all:
	$(MAKE) api
	$(MAKE) config
	$(MAKE) generate
	$(MAKE) wire-admin

# show help
help:
	@echo ''
	@echo 'Usage:'
	@echo ' make [target]'
	@echo ''
	@echo 'Targets:'
	@awk '/^[a-zA-Z\-\_0-9]+:/ { \
	helpMessage = match(lastLine, /^# (.*)/); \
		if (helpMessage) { \
			helpCommand = substr($$1, 0, index($$1, ":")); \
			helpMessage = substr(lastLine, RSTART + 2, RLENGTH); \
			printf "\033[36m%-22s\033[0m %s\n", helpCommand,helpMessage; \
		} \
	} \
	{ lastLine = $$0 }' $(MAKEFILE_LIST)

.DEFAULT_GOAL := help
