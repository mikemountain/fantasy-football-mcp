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
- [x] S1. `get_keeper_history(manager?, player?)`: Sam Keeper kept 2025 and 2026; points 57.0 and 65.0.
  Files: `internal/mcpserver/keepers.go`, `internal/mcpserver/keepers_test.go`,
  `internal/mcpserver/server.go`, `internal/mcpserver/hardening_test.go`, `cmd/server/main_test.go`,
  `README.md`, `eval/questions.md`. Player names match kept players only (never guess).
- [x] S2. `get_waiver_activity(season?)`: bids placed, FAAB spent, waivers lost, overbid vs runner-up
  (Dave overbid 8 on Wade Waiver; uncontested claims have no overbid).
  Files: `internal/stats/waivers.go`, `internal/stats/waivers_test.go`, `internal/mcpserver/waivers.go`,
  `internal/mcpserver/waivers_test.go`, `internal/mcpserver/server.go`, `internal/mcpserver/hardening_test.go`,
  `cmd/server/main_test.go`, `README.md`, `eval/questions.md`. Managers are those with a roster in the
  selected seasons; the runner-up is the highest losing bid not above the winning bid. Failed
  claims are split by reason in Bug 3.
- [ ] S3. `get_live_week` behind an interface, tested with `httptest`, 3s timeout, short cache.
- [x] S4. `get_draft_report(report, season_from?, season_to?, position?, include_keepers?, after_round?,
  hit_rank?, limit?)` with reports `most_drafted` and `late_hits` (60 min).
  Files: `testdata/fixture.sql` (needs approval), `internal/analytics/query.go`,
  `internal/analytics/draft_values.go`, `internal/analytics/draft_values_test.go`,
  `internal/stats/drafts.go`, `internal/stats/drafts_test.go`, `internal/mcpserver/drafts.go`,
  `internal/mcpserver/drafts_test.go`, `internal/mcpserver/server.go`,
  `internal/mcpserver/hardening_test.go`, `cmd/server/main_test.go`, `README.md`, `eval/questions.md`.
  - A pick's value is the player's regular-season points that season on *any* league roster
    (`team_week_players` joined to `team_weeks`, `game_type = 'regular'`, not PENDING). Main league
    only. Keepers are left out of pools and credit unless `include_keepers`.
  - `stats.RankDraftPicks`: per season and position, draft order and finish rank among drafted
    players (ties broken by pick_no). `most_drafted`: distinct managers, times, seasons; sorted
    managers ↓, times ↓, name. `late_hits`: picks in rounds after `after_round` (default 8) that
    finished top `hit_rank` at their position (default = teams in that draft); per manager late
    picks, hits, hit rate and the hits; sorted hits ↓, hit rate ↓.
  - Description says points are missing for weeks a player was unrostered.
  Accept: fixture "Drafts" EXPECTED block · most_drafted: Ryan Runner 2 managers first, Quinn
  Passer 1 manager 2 times, Sam Keeper only with `include_keepers` · late_hits 2025, after_round 2,
  hit_rank 2: Dave 1 (Larry Late RB1), Daniel 1 (Wes Late WR1), Chris 0 · hit_rank omitted (4):
  Quincy Backup QB3 also a hit · a pick with no points is never a hit (2026 with keepers: Kyle
  Kept is the only WR but scored 0) · Ryan Runner 2025 = 60 (W4 playoff 12 excluded) · Larry Late 75 =
  30 for Dave + 45 for Chris · unknown report, `after_round: 0`, `hit_rank: 0`,
  `season_from > season_to` → `IsError` · real league: every main-league season 2019–2026 has
  drafts (12 teams, 14–15 rounds) and scoring; 1–5 drafted players a season were never rostered.
- [x] S4b. `late_hits` uses a weekly-starter line (30 min).
  Files: `internal/analytics/query.go`, `internal/analytics/draft_values.go`,
  `internal/analytics/draft_values_test.go`, `internal/stats/drafts.go`, `internal/stats/drafts_test.go`,
  `internal/mcpserver/drafts.go`, `internal/mcpserver/drafts_test.go`.
  - Why: on the real league, top 12 among drafted players made 70 of 74 late kickers and 35 of 36
    late defenses hits, but only 8 of 130 late RBs (about 11 kickers and 5 defenses are drafted a season).
  - Each pick carries `starter_slots`: the league's starting slots for its position that season
    (FLEX and SUPER_FLEX not counted). Default hit_rank = teams × max(starter_slots, 1), so the real
    league's line is top 24 RB/WR and top 12 QB/TE. An explicit `hit_rank` still applies to all.
  - `late_hits` leaves out K and DEF unless `position` names one; `filters.excluded_positions` says so.
  Accept: fixture slots QB 1, RB 1, WR 0 · fixture late_hits answers unchanged (4 × max(slots, 1) = 4) ·
  stats: 2 RB slots in a 4-team draft makes RB8 a hit and RB9 not · a test-only late kicker is left out by
  default and is a hit with `position: "K"` · real league after round 8: WR 42, RB 19, QB 21, TE 34 hits.
- [x] S5. `get_draft_report` reports `position_value` and `misses` (40 min).
  Files: `internal/stats/drafts.go`, `internal/stats/drafts_test.go`, `internal/mcpserver/drafts.go`,
  `internal/mcpserver/drafts_test.go`, `README.md`, `eval/questions.md`.
  - `position_value`: the k-th player drafted at a position is expected to score what the k-th best
    finisher scored; delta = actual − expected (sums to 0 per season and position). Rows
    (position, manager, picks, total, avg), sorted position, avg ↓.
  - `misses`: a miss is a pick that a same-position player drafted later outscored; regret = best
    such player's points − pick's points. Per manager picks, misses, miss rate, total regret,
    regret per pick, biggest miss; sorted regret per pick ↓.
  Accept (2025): RB Dave +22.5, Michael −15, Chris −30 · WR Daniel +15, Chris −5, Michael −25 ·
  misses Michael 25.00/pick (Ryan→Larry 15, Walt→Wes 35), Chris 18.33, Dave 11.67, Daniel 1.67 ·
  biggest single miss Chris, Rex Rusher → Larry Late 45.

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

## [x] Bug 3. `get_waiver_activity` splits failed claims by reason (25 min)
Files: `internal/stats/waivers.go`, `internal/stats/waivers_test.go`,
`internal/mcpserver/waivers.go`, `internal/mcpserver/waivers_test.go`, `README.md`,
`eval/questions.md`
- Bug: every failed waiver claim counted as a waiver lost and could be the runner-up. On the real
  league only 577 of 800 failed claims lost to another owner (213 roster full, 9 over budget,
  1 locked drop), and 17 of 310 runners-up were roster failures.
- `stats.ClassifyWaiverFailure(notes)`: no note or "claimed by another owner" → lost; any other
  note → other. Managers gain `failed_other`; `bids_placed = won + lost + failed_other`. A claim's
  runner-up and `bidders` come only from the bids it beat (outbid, not above the winning bid).
Accept: fixture unchanged (NULL notes count as lost, so every EXPECTED value stands) · test-only
claims: Daniel's roster-full $25 on Wade Waiver leaves runner-up Chris 22, overbid 8; Michael's
over-budget $3 leaves Fred Faab uncontested · rerun eval #15b: 577 lost, 223 `failed_other`,
contested wins 310 → 297.
Note: the stats case "a failed bid above the winning bid is not the runner-up" changes `bidders`
3 → 2; that test's own comment says the 40 failed for another reason. Said so in the `[red]` commit.

---

Background for F2: `config/league.json` (`supplemental_league_ids`) is applied by `cmd/sync` when
it builds `data/league.db`, and the data is correct there. The server never shows it:
`analytics.ListManagerGames` hard-codes `is_supplemental = 0`, and no tool has a way to include
the 2020 league.

## Feature 1. Team names in tool output: dropped (2026-12-14)
Not built. Tool output names people by manager, not by team. Team names come only from
`season_teams.team_name`, where `cmd/sync` has already applied `team_name_overrides` from
`config/league.json`; teams without an entry keep their Sleeper name. Checked against
`data/league.db`: all 10 overrides are present (e.g. 2026 roster 3 is `Two Christians`).
No server change is needed.

## [ ] Feature 2. Opt-in supplemental seasons (35 min)
Files: `testdata/fixture.sql` (needs approval), `internal/analytics/games.go`,
`internal/analytics/query.go`, `internal/analytics/analytics_test.go`,
`internal/mcpserver/splits.go`, `internal/mcpserver/splits_test.go`,
`internal/mcpserver/h2h.go`, `internal/mcpserver/h2h_test.go`,
`internal/mcpserver/leaderboard.go`, `internal/mcpserver/leaderboard_test.go`,
`README.md`, `eval/questions.md`
- Fixture (ask before committing): add league `L2020S`, season 2020, `is_supplemental = 1`,
  2 rosters: 1 Michael, 2 Chris. One completed regular week 1:
  Michael 120.0 beats Chris 100.0 (margin 20.0). Optimal 120.0 for both, bench 40 for both, so
  per-game points left stay Michael 0 and Chris 20. Add a "Supplemental (2020)" section to
  the EXPECTED block with the arithmetic below.
- `ListManagerGames(ctx, managerID, includeSupplemental bool)`; the SQL uses the existing
  `(? = 1 OR l.is_supplemental = 0)` pattern. `ManagerGame` gains `IsSupplemental`.
- `query_game_splits`, `get_head_to_head` and `get_leaderboard` take optional
  `include_supplemental` (default false), echoed in `filters`. Game rows report
  `is_supplemental`. The leaderboard drops its `IsSupplemental` skip only when the flag is set.
- Descriptions say the default excludes the 2020 supplemental league and how to include it.
  README "Data" section and `eval/questions.md` stop saying 2020 is excluded *everywhere*.
Accept: default (flag absent) → every existing EXPECTED value unchanged · with
`include_supplemental: true`: Michael 4-2-1, win% (4 + 0.5) / 7 = .643 · Michael week 1 2-1
(2020 W, 2025 L, 2026 W) · h2h vs Michael: Chris 0-2-1 (order Dave, Daniel, Chris unchanged) ·
ppg Michael 796.0 / 7 = 113.71, Chris 709.5 / 7 = 101.36, Daniel still lowest at 94.33 ·
biggest margin still 41.0 · points_left_on_table Michael 0, Chris 140 / 7 = 20 per game ·
the 2020 row has `is_supplemental: true` · manual run: a 2020 game against the real league
shows `COVIDirty Dozen` data; record it in `eval/questions.md`.
Out of scope: listing 2020 in `league://seasons` (stays main-league only); supplemental data in
`rules_question`.