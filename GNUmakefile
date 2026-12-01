default: fmt lint install generate

build:
	go build -v ./...

install: build
	go install -v ./...

# golangci-lint is pinned in its own module (tools/golangci-lint) so its
# dependencies never mix with the provider's.
lint:
	go tool -modfile=tools/golangci-lint/go.mod golangci-lint run ./...

# Formats examples/ and regenerates docs/ (directives in main.go).
generate:
	go generate ./...

fmt:
	gofmt -s -w -e .

test:
	go test -v -cover -timeout=120s -parallel=10 ./...

testacc:
	TF_ACC=1 go test -v -cover -timeout 120m -p 1 ./...

.PHONY: fmt lint test testacc build install generate
