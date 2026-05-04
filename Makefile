.PHONY: run build test tidy fmt vet clean

DB_PATH ?= ./bm_project.db

run:
	go run ./cmd/server

build:
	go build -o bin/server ./cmd/server

test:
	go test ./...

tidy:
	go mod tidy

fmt:
	go fmt ./...

vet:
	go vet ./...

clean:
	rm -f $(DB_PATH) bin/server
