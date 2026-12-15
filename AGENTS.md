# AGENTS.md

Instructions for AI coding agents working in this repo. Read fully before making changes.

## What this is
A read-only MCP server (stdio) that answers questions about one Sleeper fantasy
football league (2019–present) from a pre-built SQLite database, plus the league
constitution (.docx). The database is produced by a separate pipeline and is
**never written to** by this server.

## Stack
- Go (latest stable), module root at repo root
- MCP: `github.com/modelcontextprotocol/go-sdk/mcp` (typed tool handlers, schema from structs)
- SQLite: `modernc.org/sqlite` (pure Go, no cgo — must build on any OS)
- Standard library for everything else. **Ask before adding any dependency.**

## Commands
Use these `go` commands directly. They are the source of truth.
- Test: `go test -race ./...` (must pass before every `[green]` commit).
  `-race` needs a C compiler (gcc on Windows via MSYS2 UCRT64, Xcode Command Line
  Tools on macOS). If it fails with a cgo or compiler error, run `go test ./...`
  instead and say so in your report. Never install tools yourself.
- Lint: `go vet ./...`, plus `staticcheck ./...` only if it is already on PATH.
- Run: `go run ./cmd/server -db <abs path>/data/league.db -constitution <abs path>/data/constitution.docx`

The `Makefile` (created by TASKS.md ticket 0) wraps exactly these commands for
reviewers on macOS and Linux: `make test`, `make lint`, `make run`. The primary
developer machine is Windows without `make`, so don't rely on it.

## Portability (built on Windows, reviewed on macOS)
- Build paths with `filepath.Join`; never hard-code `/` or `\` separators.
- The server is launched by an MCP client from an unknown working directory.
  `-db` and `-constitution` must be absolute paths, or are resolved relative to
  the executable, never to the current working directory. Fail fast with a clear
  error naming the path that wasn't found.
- Tests find the repo root by walking up to `go.mod`, not by assuming the working directory.
- Shell scripts use LF line endings (`.gitattributes`: `*.sh text eol=lf`).

## Layout
Module path is `ffmcp`. Every package keeps its SQL as constants in its own
`query.go`; follow that pattern and do not inline SQL in other files.

- `cmd/sync/`            — CLI that builds `data/league.db` from the Sleeper API
  (`full`, `current`, `rebuild`, `verify`). This is the data pipeline, not the MCP server.
- `config/league.json`   — league IDs, manager alias merges, team-name overrides, `db_path`.
- `data/league.db`       — the SQLite database the server reads (plus `-wal`/`-shm` sidecars).
- `bin/`                 — local build outputs (gitignored).
- `internal/config/`     — loads and validates `league.json`.
- `internal/db/`         — `Open` (read/write, used by sync), `OpenReadOnly`
  (`mode=ro`, `query_only`), and migrations.
- `internal/db/migrations/` — `001_bronze_raw` (raw Sleeper payloads), `002_silver_schema`
  (normalised tables), `003_gold_views` (`v_*` views the server should prefer).
- `internal/sleeper/`    — Sleeper HTTP client and the bronze-layer sync with payload caching.
- `internal/normalize/`  — bronze → silver: seasons, standings, players, and optimal-lineup
  maths (`optimal.go`).
- `internal/verify/`     — audits the silver data against bronze payloads and league invariants.
- `internal/analytics/`  — `Repository`: typed, parameterised read queries (managers,
  head-to-head, matchups, players, seasons/rules, transactions/FAAB, drafts/keepers,
  name resolution) plus `readonly_sql.go`. Tests: `analytics_test.go`, `integration_test.go`.

Not yet created (the MCP server goes here):
- `cmd/server/`          — flags, wiring, stdio transport. No logic.
- `internal/mcpserver/`  — tool/resource/prompt registration and input validation;
  calls `internal/analytics`.
- `internal/stats/`      — pure functions over structs (splits, leaderboards). No I/O.
- `internal/testutil/`   — `OpenFixture(t)`: in-memory DB with migrations + fixture.
- `internal/rules/`      — constitution .docx → markdown text.
- `eval/questions.md`    — the brief's questions, tool chains used and real answers.
- `testdata/`            — `fixture.sql` (tiny hand-written league) and `constitution.docx`.

## Scope
Work comes from `TASKS.md`, one ticket at a time. Touch only the files the ticket
lists. If the ticket seems to need another file, a new dependency or a new tool,
stop and ask. Don't start the next ticket, and don't "improve" code outside the ticket.

## Workflow: red/green TDD (non-negotiable)
1. Write a failing test first. Run it; confirm it fails for the right reason.
2. Commit: `test(<area>): <behaviour> [red]`. **Stop here and show the test.**
   Continue only after the human approves it.
3. Write the minimum code to pass. Run `make test`.
4. Commit: `feat(<area>): <behaviour> [green]`
5. Refactor only with tests green; commit `refactor(...)`.
Never edit a test to make it pass unless the test was wrong; say so in the commit.

## Stop rule
An attempt is one code change followed by a test or lint run against the same failure.
If tests or linters still fail after 3 attempts, stop and report: the failing check,
what you tried, and the root blocker as you understand it. Never weaken an assertion,
skip or delete a test, add `//nolint`, or loosen a lint config to get to green.
(A failing test at a `[red]` checkpoint is expected and is not a failed attempt.)

## Testing rules
- `internal/store` tests run against `testdata/fixture.sql` loaded into an in-memory DB.
  Expected values in fixtures must be hand-calculable; comment the arithmetic.
- `internal/stats` tests are table-driven and cover edge cases: ties, byes,
  zero games, co-owned teams, playoff vs regular season.
- `internal/mcpserver` tests use the SDK's in-memory transports and call tools
  as a real client would (contract tests): valid input, invalid input, unknown manager.
- Do not mock the database. Use the fixture.

## Domain rules (get these right)
- Default to **regular season** (`game_type = 'regular'`) unless the caller asks for playoffs.
- Ties count as half a win in win percentage. `BYE` and `PENDING` weeks are excluded.
- Always group by `manager_id` (canonical), never by Sleeper user or roster id.
- Prefer the `v_*` gold views over raw tables where one fits.
- A "close game" is `abs(margin) < threshold`, default 5.0, caller-configurable.
  Ties (margin 0) count as close.
- Test expectations live in the EXPECTED block of `testdata/fixture.sql`. Don't change
  fixture data to make a test pass; ask first.

## Guardrails enforced by `.claude/settings.json`
Edits to the sync pipeline (`cmd/sync`, `internal/sleeper|normalize|verify`), migrations,
`config/`, `data/` and `.claude/` are denied. `go get`, `go mod`, commits and edits to
`testdata/`, `go.mod`, `AGENTS.md` and `TASKS.md` need approval. A Stop hook blocks
ending a turn while `go build` or `go vet` fails. Don't try to work around these.

## MCP conventions
- Tool names: `snake_case` verbs (`get_head_to_head`, `query_game_splits`).
- Every tool description says what it answers, its defaults and one example question.
- Inputs: names are resolved through `resolve_manager`. Ambiguous names return
  candidates; never guess.
- Bad input is a tool result with `IsError: true` and a message the model can act on.
  Go errors returned from handlers are for genuine server faults only.
- Cap list results (default 25, max 100) and say in the output when truncated.
- No arbitrary SQL tool. All queries are parameterised; never build SQL with string concatenation.

## Hardening
- Open the DB read-only: `file:<path>?mode=ro` and `PRAGMA query_only=ON`.
- Every query takes a `context.Context` with a timeout (default 2s).
- Log to stderr only; stdout is the MCP transport.

## Out of scope (do not build)
Live Sleeper API calls, writes of any kind, HTTP transport, auth, projections or
"favored/underdog" analysis (no projection data exists), embeddings or RAG.

## Definition of done (per tool)
Red and green commits exist · contract test covers success and error paths ·
description includes an example question · entry added to README tool table ·
question in `eval/questions.md` answered correctly in a manual client run.
