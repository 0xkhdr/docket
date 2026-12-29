.PHONY: build check check-storage check-headless

build:
	go build -o bin/docket ./cmd/docket

check-headless: build
	python3 tests/headless_documents.py ./bin/docket
	python3 tests/headless_decisions.py ./bin/docket
	python3 tests/headless_git.py ./bin/docket
	python3 tests/headless_mcp.py ./bin/docket

check:
	@test -z "$$(gofmt -l cmd internal)" || { gofmt -l cmd internal; exit 1; }
	go vet ./...
	go test -race ./...

check-storage:
	@test -z "$$(gofmt -l spikes/storage)" || { gofmt -l spikes/storage; exit 1; }
	cd spikes/storage && CGO_ENABLED=0 go vet -mod=readonly ./...
	cd spikes/storage && CGO_ENABLED=0 go test -mod=readonly -count=1 ./...
