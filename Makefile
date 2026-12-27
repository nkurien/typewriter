.PHONY: test test-race lint fmt vet build install check

fmt:
	gofmt -w .

vet:
	go vet ./...

test:
	go test -v -count=1 ./...

test-race:
	go test -race -cover -count=1 ./...

lint: vet
	@test -z "$$(gofmt -l .)" || (echo "Unformatted files:"; gofmt -l .; exit 1)
	@if command -v golangci-lint >/dev/null 2>&1; then \
		golangci-lint run ./...; \
	else \
		echo "Note: install golangci-lint (brew install golangci-lint) for extended linting."; \
	fi

check: lint test-race

build:
	go build -o typewriter ./cmd/typewriter

install:
	go install ./cmd/typewriter
