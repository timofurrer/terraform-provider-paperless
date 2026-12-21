GOBIN=$(shell pwd)/bin
COMPOSE ?= $(shell command -v docker >/dev/null 2>&1 && echo "docker compose" || echo "podman-compose")

ifdef RUN
TESTARGS += -test.run $(RUN)
endif

default: fmt lint install generate

build:
	go build -v ./...

playground:
	GOBIN=$(GOBIN) go install -v

install: build
	go install -v ./...

lint:
	golangci-lint run

generate:
	cd tools; go generate ./...

fmt:
	gofmt -s -w -e .

test:
	go test -v -cover -timeout=120s -parallel=10 $(TESTARGS) ./...

# Acceptance tests against a real Paperless-ngx: PAPERLESS_URL and
# PAPERLESS_TOKEN must point at a disposable instance (make testenv-up).
testacc:
	TF_ACC=1 go test -v -cover -timeout 120m $(TESTARGS) ./...

# The same against OpenTofu (tofu from mise.toml or PATH).
testacc-tofu:
	TF_ACC=1 TF_ACC_TERRAFORM_PATH="$$(command -v tofu)" TF_ACC_PROVIDER_HOST=registry.opentofu.org \
		TF_ACC_PROVIDER_NAMESPACE=timofurrer go test -v -cover -timeout 120m $(TESTARGS) ./...

# Disposable Paperless-ngx on 127.0.0.1:8000 (testenv/compose.yaml), then:
#   eval "$$(testenv/token.sh)" && make testacc
testenv-up:
	$(COMPOSE) -f testenv/compose.yaml up -d

testenv-down:
	$(COMPOSE) -f testenv/compose.yaml down -v

.PHONY: fmt lint test testacc testacc-tofu build install generate playground testenv-up testenv-down
