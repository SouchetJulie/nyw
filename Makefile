# Same checks locally and in CI. Run "make check" before pushing.

GOVULNCHECK_VERSION := v1.11.0

.PHONY: check lint fmt test build vuln clean

check: lint test build vuln

# The expected golangci-lint version is set in .github/workflows/ci.yml.
# Markdown is formatted by dprint (version in .github/workflows/ci.yml).
lint:
	golangci-lint run
	dprint check

fmt:
	golangci-lint fmt
	dprint fmt

# The race detector needs cgo; the released binary does not.
test:
	CGO_ENABLED=1 go test -race ./...

build:
	CGO_ENABLED=0 go build -trimpath -o bin/nyw ./cmd/nyw

# Needs network access to download the vulnerability database.
vuln:
	go run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) ./...

clean:
	rm -rf bin
