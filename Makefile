.PHONY: build check

build:
	go build -o bin/docket ./cmd/docket

check:
	@test -z "$$(gofmt -l cmd)" || { gofmt -l cmd; exit 1; }
	go vet ./...
	go test -race ./...
