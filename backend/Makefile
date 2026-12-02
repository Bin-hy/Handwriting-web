.PHONY: build test test-integration lint proto migrate

build:
	go build ./...

test:
	go test ./...

test-integration:
	INTEGRATION=1 go test ./...

lint:
	go vet ./...

proto:
	buf generate

migrate:
	go run ./cmd/migrate up
