.PHONY: build check check-storage

build:
	go build -o bin/docket ./cmd/docket

check:
	@test -z "$$(gofmt -l cmd internal)" || { gofmt -l cmd internal; exit 1; }
	go vet ./...
	go test -race ./...

check-storage:
	@test -z "$$(gofmt -l spikes/storage)" || { gofmt -l spikes/storage; exit 1; }
	cd spikes/storage && CGO_ENABLED=0 go vet -mod=readonly ./...
	cd spikes/storage && CGO_ENABLED=0 go test -mod=readonly -count=1 ./...
