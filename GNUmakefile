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

# Runs every fuzz test (func FuzzX in a _test.go file) for FUZZTIME each: go test fuzzes one
# target per call. A failing input is saved in the package's testdata/fuzz/FuzzX/.
FUZZTIME ?= 30s
fuzz:
	@for dir in $$(grep -rl --include='*_test.go' '^func Fuzz' internal | xargs -n1 dirname | sort -u); do \
		for target in $$(grep -h '^func Fuzz' $$dir/*_test.go | sed 's/^func \(Fuzz[A-Za-z0-9_]*\).*/\1/'); do \
			echo "== $$target ./$$dir"; \
			go test -run '^$$' -fuzz "^$$target\$$" -fuzztime $(FUZZTIME) ./$$dir || exit 1; \
		done; \
	done

.PHONY: fmt lint test testacc fuzz build install generate
