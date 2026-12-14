# Wraps the AGENTS.md commands for reviewers on macOS and Linux.
# The Windows dev machine has no make; run the go commands directly there.

.PHONY: test lint run

test:
	go test -race ./...

# staticcheck runs only if it is already on PATH (AGENTS.md: never install tools).
lint:
	go vet ./...
	@if command -v staticcheck >/dev/null 2>&1; then staticcheck ./...; else echo "staticcheck not on PATH; skipped"; fi

# Absolute paths: the server resolves relative ones against its executable, and
# go run builds the executable in a temp directory.
run:
	go run ./cmd/server -db $(CURDIR)/data/league.db -constitution $(CURDIR)/data/constitution.docx
