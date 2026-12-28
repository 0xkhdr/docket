.PHONY: build check

build:
	go build -o bin/docket ./cmd/docket

check:
	@test -z "$$(gofmt -l cmd internal)" || { gofmt -l cmd internal; exit 1; }
	go vet ./...
	go test -race ./...
