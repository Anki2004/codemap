.PHONY: build test run

build:
	go build -o bin/codemap ./cmd/codemap

test:
	go vet ./... && go test -race ./...

run:
	go run ./cmd/codemap scan .
