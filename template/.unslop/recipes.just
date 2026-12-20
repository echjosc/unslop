# The unslop command contract. Managed by `unslop update`: don't edit this file.
# To change a recipe, define one with the same name in the Justfile: yours wins.
# To keep unslop's steps and add your own, make yours depend on unslop's: check-fast: _unslop-check-fast
# Each recipe fails loudly until you implement it: a gate that silently passes is worse than none.

[default]
[private]
default:
    @just --list

# Install pinned tools and dependencies (safe to run repeatedly)
setup: _unslop-setup

# Run the project locally
dev: _unslop-dev

# Reset local state: databases, caches, generated files
reset: _unslop-reset

# Apply formatting and safe lint fixes
fix: _unslop-fix

# Run the unit tests with verbose output
test: _unslop-test

# Fast checks on what changed (lint, typecheck, unit tests). Should take seconds.
check-fast: _unslop-check-fast

# Everything CI runs: all checks, build, end-to-end and verification tests
check: _unslop-check

[private]
_unslop-setup:
    mise install
    @just _todo setup

[private]
_unslop-dev:
    @just _todo dev

[private]
_unslop-reset:
    @just _todo reset

[private]
_unslop-fix:
    @just _todo fix

[private]
_unslop-test:
    @just _todo test

[private]
_unslop-check-fast:
    @just _todo check-fast

[private]
_unslop-check:
    @just _todo check

[private]
_todo name:
    @echo "unslop: 'just {{name}}' is not implemented yet. Define the recipe in the Justfile (see the unslop stacks/ notes)." >&2
    @exit 1
