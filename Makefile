.PHONY: build test lint fmt cover check hooks

build:
	go build -o jumper .

test:
	go test -race ./...

lint:
	golangci-lint run ./...

fmt:
	golangci-lint fmt ./...

cover:
	go test -cover ./...

check: lint test

# Run once after cloning: git does not turn on a repository's hooks by itself.
hooks:
	git config core.hooksPath .githooks
