.PHONY: build web test lint

web:
	npm --prefix web ci
	npm --prefix web run build

build: web
	mkdir -p bin
	CGO_ENABLED=0 go build -trimpath -o bin/mcp-llm-qa .

test:
	go test ./...

lint:
	@test -z "$$(gofmt -l *.go)" || (gofmt -l *.go && exit 1)
	go vet ./...
