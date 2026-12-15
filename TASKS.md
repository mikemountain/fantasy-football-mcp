# TASKS.md

Work these **one at a time, in order**. One ticket per prompt, then `/clear`.
Each ticket lists the only files it may touch. If a ticket seems to need
anything else, stop and ask. Do not start the next ticket on your own.

Expected values come from the EXPECTED block in `testdata/fixture.sql`.
Time budgets are for the whole ticket, red and green.

Status: [ ] not started · [~] in progress · [x] done

---

## [x] 0. Scaffold (15 min)
Files: `go.mod`, `go.sum`, `Makefile`, `.gitattributes`, `cmd/server/main.go`, `cmd/server/main_test.go`,
`internal/mcpserver/server.go`
- Add `github.com/modelcontextprotocol/go-sdk` (needs approval).
- `Makefile` targets `test`, `lint`, `run` that wrap the AGENTS.md `go` commands exactly
  (for macOS/Linux reviewers; it isn't run on the Windows dev machine).
- `.gitattributes` with `*.sh text eol=lf`.
- `mcpserver.New(deps) *mcp.Server` with name `ffmcp` and no tools yet.
- `cmd/server` flags `-db`, `-constitution`; relative paths resolve against the executable's
  directory, not the working directory; opens the DB with `db.OpenReadOnly`; serves over stdio.
Accept: a smoke test connects through in-memory transports, initializes, and `ListTools` returns 0 tools ·
a missing `-db` file fails at startup with an error naming the resolved path.

## [x] 1. Test fixture loader (10 min)
Files: `internal/testutil/fixture.go`, `internal/testutil/fixture_test.go`
- `testutil.OpenFixture(t) *sql.DB`: finds the repo root by walking up to `go.mod`; in-memory DB,
  `foreign_keys=ON`, applies
  migrations `002` and `003` from `internal/db/migrations`, then `testdata/fixture.sql`.
Accept: 4 managers; `PRAGMA foreign_key_check` returns no rows; DB is closed via `t.Cleanup`.

## [x] 2. `resolve_manager` tool (15 min)
Files: `internal/mcpserver/resolve.go`, `internal/mcpserver/resolve_test.go`
(may call `internal/analytics`; do not edit it)
- Input: `name` (required). Matches canonical name, display name and username, case-insensitive.
- Output: either a single `manager_id` and name, or `candidates` when ambiguous.
Accept: "Mike", "MikeT", "mikey2019" → mgr_michael · "Da" → candidates Dave, Daniel
· "Zed" → `IsError` with a message suggesting a list of managers · empty → `IsError`.

## [x] 3. `query_game_splits` tool (30 min)
Files: `internal/mcpserver/splits.go`, `internal/mcpserver/splits_test.go`,
`internal/stats/splits.go`, `internal/stats/splits_test.go`
- Input: `manager` (required); optional `season_from`, `season_to`, `scope`
  (regular|playoffs|all, default regular), `week`, `after_result` (W|L),
  `max_margin`, `opponent`.
- Output: W-L-T, win %, games, avg PF/PA, and the matching games (cap 25, report truncation).
- "after_result" means the previous game for this manager in the same season.
Accept: Michael after a loss 2-0 · Chris in week 2 0-2 · Michael week 1 1-1 ·
Michael close games (max_margin 5) 0-1-1 · PENDING week never counted ·
`week: 0` and `scope: "x"` → `IsError`.

## [x] 4. `get_head_to_head` tool (20 min)
Files: `internal/mcpserver/h2h.go`, `internal/mcpserver/h2h_test.go`
- Input: `manager` (required), optional `opponent`, `scope`.
- No opponent: one row per opponent (record, point diff, biggest win, biggest loss),
  sorted best-for-opponent first (win %, then point diff).
- With opponent: that pairing's record and every game.
Accept: vs Michael → Dave first (1-1, −20), then Daniel (1-1, −36), then Chris (0-1-1) ·
scope all: Michael vs Chris 2-0-1 · biggest margin 41.0 (2026 W3), not 40.0.

## [x] 5. `get_leaderboard` tool (30 min)
Files: `internal/mcpserver/leaderboard.go`, `internal/mcpserver/leaderboard_test.go`,
`internal/stats/leaderboard.go`, `internal/stats/leaderboard_test.go`
- Input: `metric` (enum), optional `season_from`, `season_to`, `limit` (default 10),
  `close_margin` (default 5.0).
- Metrics: `ppg`, `best_season_pf`, `win_pct`, `luck` (PF rank minus finish rank),
  `points_left_on_table`, `bottom_half_finishes`, `close_game_win_pct`.
Accept: ppg Michael 112.67 top, Daniel 94.33 bottom · best_season_pf from 2026 → Michael 366.0 ·
points_left_on_table Michael 0, Chris 120 · bottom_half_finishes: Dave and Daniel 0 (2026 ignored,
no final standings) · close_game_win_pct Dave and Daniel 3-1 · unknown metric → `IsError`
listing valid metrics.

## [x] 6. `league://seasons` resource (15 min)
Files: `internal/mcpserver/resources.go`, `internal/mcpserver/resources_test.go`
- JSON: each season with status, team count, playoff teams, scoring rules that changed
  from the previous season, and `data_as_of` (latest completed week of the latest season).
Accept: shows `rec` 0.5 → 1.0 in 2026 · `data_as_of` is 2026 week 3.

## [x] 7. Constitution resource + `rules_question` prompt (25 min)
Files: `internal/rules/docx.go`, `internal/rules/docx_test.go`,
`internal/mcpserver/resources.go`, `internal/mcpserver/prompts.go`,
`internal/mcpserver/prompts_test.go`
- `rules.ExtractText(path)`: unzip `word/document.xml`, keep paragraphs and headings.
  Stdlib only (`archive/zip`, `encoding/xml`).
- Resource `league://constitution` (text/markdown). Missing file → resource absent, server still starts.
- Prompt `rules_question(question)`: tells the model to read the constitution, quote the
  section it relies on, and say plainly when the document does not answer.
Accept: tests build a tiny .docx in memory (no binary fixture) · headings preserved ·
corrupt file → error, not panic.

## [x] 8. `rivalry_report` prompt (10 min)
Files: `internal/mcpserver/prompts.go`, `internal/mcpserver/prompts_test.go`
- Args: `manager_a`, `manager_b`. Instructs the model to call `resolve_manager`,
  `get_head_to_head` and `query_game_splits`, then write a short report.
Accept: prompt lists the tools by their registered names (test fails if a name drifts).

## [x] 9. Hardening pass (20 min)
Files: `internal/mcpserver/*`
- Every handler uses a 2s context timeout. Every list is capped. Every tool has a contract test
  for one invalid input. Descriptions include defaults and an example question.
Accept: `go test -race ./...` and `go vet ./...` clean; a table test asserts every registered tool has a
description containing "Example:".

## [x] 10. Evaluation and README (20 min)
Files: `README.md`, `eval/questions.md`
- `eval/questions.md`: each question from the brief, the tool chain used, and the answer from a
  manual run against `data/league.db`.
- README: macOS setup (`make test`, `go build -o bin/ffmcp-server ./cmd/server`, and a Claude
  Desktop config example using absolute paths), tool/resource/prompt table, DECISIONS (why no raw SQL tool, why no live API,
  why favored/underdog is cut), and how the agent was managed (this file, AGENTS.md, settings).

---

## Stretch (only if 0–10 are done)
- [ ] S1. `get_keeper_history(manager?, player?)`: Sam Keeper kept 2025 and 2026; points 57.0 and 65.0.
- [ ] S2. `get_waiver_activity(season?)`: bids placed, FAAB spent, waivers lost, overbid vs runner-up
  (Dave overbid 8 on Wade Waiver; uncontested claims have no overbid).
- [ ] S3. `get_live_week` behind an interface, tested with `httptest`, 3s timeout, short cache.

---

## [x] Bug 1. `points_left_on_table` per game (20 min)
Files: `internal/stats/leaderboard.go`, `internal/stats/leaderboard_test.go`,
`internal/mcpserver/leaderboard.go`, `internal/mcpserver/leaderboard_test.go`,
`eval/questions.md`
- Bug: `points_left_on_table` ranks by career total (sum of optimal − points), so managers
  with fewer games look like better lineup setters. On the real league, joecarrigan ranks
  1st with 41 games against everyone else's 96; per game he is 5th and BigTuna1 is best.
- `value` becomes points left per completed game (total / games, 2 decimals), fewest first.
  Each row also reports `total_points_left` (2 decimals) next to the existing `games`.
- Update `value_meaning` and the metric's line in the tool description to say "per game".
Accept: stats table test with unequal games: A has 2 games and 20 left (10.00/game), B has
10 games and 50 left (5.00/game) → B ranks 1st, although A's total is lower · fixture via MCP:
Michael 0, Dave 5, Daniel 10, Chris 20 per game (fixture: "Michael 0, Dave 5, Daniel 10,
Chris 20 every completed week"), totals 0 / 30 / 60 / 120 still reported · bench points
(240 each) still rank nobody · rerun eval #6 and replace its ⚠️ with the new answer.
Note: the existing `[mcpserver]` expectation `"2 Dave 30"` changes to per game. The test
was wrong for the question it answers; say so in the `[red]` commit.
Out of scope: `bottom_half_finishes` and `luck` are also counts over seasons, so managers
with fewer seasons get the same advantage. Make that a separate ticket if you want it.