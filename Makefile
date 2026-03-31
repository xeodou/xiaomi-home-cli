BINARY    := xiaomi-home-cli
CMD       := ./cmd/xiaomi-home-cli
BUILD_OUT := main

GOFLAGS   := -trimpath
LDFLAGS   := -s -w

.PHONY: build test clean lint fmt vet run install dist help

## build: compile the binary (default)
build:
	go build $(GOFLAGS) -ldflags '$(LDFLAGS)' -o $(BUILD_OUT) $(CMD)

## test: run all tests
test:
	go test ./...

## test-v: run all tests with verbose output
test-v:
	go test -v ./...

## fmt: format all Go source files
fmt:
	gofmt -w .

## vet: run go vet
vet:
	go vet ./...

## lint: run fmt + vet
lint: fmt vet

## clean: remove build artifacts
clean:
	rm -f $(BUILD_OUT)
	rm -rf dist/

## run: build and run with args (usage: make run ARGS="device list")
run: build
	./$(BUILD_OUT) $(ARGS)

## install: build and copy to /usr/local/bin
install: build
	install -m 755 $(BUILD_OUT) /usr/local/bin/$(BINARY)

## dist: cross-compile for linux/amd64 and linux/arm64
dist: clean
	mkdir -p dist
	GOOS=linux GOARCH=amd64 go build $(GOFLAGS) -ldflags '$(LDFLAGS)' -o dist/$(BINARY)-linux-amd64 $(CMD)
	GOOS=linux GOARCH=arm64 go build $(GOFLAGS) -ldflags '$(LDFLAGS)' -o dist/$(BINARY)-linux-arm64 $(CMD)

## help: show this help
help:
	@grep -E '^## ' Makefile | sed 's/^## //' | column -t -s ':'
