.PHONY: build run test fmt tidy verify

build:
	go build ./...

run:
	go run ./cmd/server

test:
	go test -timeout=120s -count=1 ./...

fmt:
	go fmt ./...

tidy:
	go mod tidy

verify: fmt tidy
	go mod verify
	go list -mod=readonly -m all
	go build ./...
	go test -timeout=120s -count=1 ./...
