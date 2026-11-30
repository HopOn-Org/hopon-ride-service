.PHONY: run build test fmt tidy

run:
	go run ./cmd/api

build:
	go build -o bin/ride-api ./cmd/api

test:
	go test ./...

fmt:
	go fmt ./...

tidy:
	go mod tidy
