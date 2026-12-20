# Go

## Recipes

```just
setup:
    mise install
    go mod download

dev:
    go run ./cmd/<app>

fix:
    gofmt -w .

test:
    go test -v ./...

check-fast:
    gofmt -l . | (! grep .)       # fails if any file needs formatting
    go vet ./...
    golangci-lint run --new-from-rev=HEAD
    go test ./...

check:
    gofmt -l . | (! grep .)
    go vet ./...
    golangci-lint run
    go test -race ./...
    go build ./...
```

Add `go` and `golangci-lint` to `mise.toml`.

## Checks worth adding early

- **golangci-lint** with `errcheck`, `staticcheck` and `gosec`, so ignored errors and common security mistakes fail the build.
- **`go test -race`** in `check`.
- **Import boundaries** (for example with `depguard`), so packages like `internal/http` can't import `internal/db` directly.
- **Table-driven tests** as the paved road for handlers and pure functions. Put the pattern in your handler contract.

## Verification

- A `call` tool that starts the service, sends saved requests, and prints status and body.
- For CLIs: run the built binary against fixture inputs and compare the output.
