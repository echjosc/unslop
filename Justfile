# unslop's own command contract.

[private]
default:
    @just --list

# Install tools and link .claude/ to the shipped harness (so this repo runs on it)
setup:
    mise install
    scripts/dev-links.sh

# Try the CLI: a dry run of `unslop init` against a scratch folder
dev:
    mkdir -p .tmp/try
    go run ./cmd/unslop init .tmp/try --dry-run

# Remove scratch, test and build output
reset:
    rm -rf .tmp dist

# Formatting, vet, unit tests, shellcheck, no silenced checks, harness links. Takes seconds.
check-fast:
    test -z "$(gofmt -l .)" || (gofmt -l . && echo "run: gofmt -w ." && exit 1)
    go vet ./...
    go test -short ./...
    shellcheck template/.claude/hooks/check-on-stop.sh template/.claude/skills/unslop-verify/bin/devserver.sh template/.claude/skills/unslop-verify/bin/scratch.sh scripts/*.sh
    scripts/check-no-silencing.sh
    scripts/dev-links.sh --check

# Everything CI runs: the above, plus integration tests (real hook, real Spec Kit), release config, build
check:
    test -z "$(gofmt -l .)" || (gofmt -l . && echo "run: gofmt -w ." && exit 1)
    go vet ./...
    go test ./...
    shellcheck template/.claude/hooks/check-on-stop.sh template/.claude/skills/unslop-verify/bin/devserver.sh template/.claude/skills/unslop-verify/bin/scratch.sh scripts/*.sh
    scripts/check-no-silencing.sh
    scripts/dev-links.sh --check
    goreleaser check
    go build -o .tmp/unslop ./cmd/unslop

# Build release archives locally without publishing (output in dist/)
snapshot:
    goreleaser release --snapshot --clean
