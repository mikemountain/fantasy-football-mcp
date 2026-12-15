# ffmcp

A read-only [MCP](https://modelcontextprotocol.io) server that answers questions about one
Sleeper fantasy football league (2019–present) and its constitution. It reads a pre-built SQLite
database (`data/league.db`) and the league constitution (`data/constitution.docx`), and speaks MCP over
stdio. It never writes to the database and never calls the Sleeper API.

Ask it things like "Who does best against Mike?", "What's my record in the game after a loss?",
"Who leaves the most points on the bench?" or "Can a team keep two players?".
`eval/questions.md` has real answers.

## Setup (macOS)

You need Go (the version in `go.mod`, currently 1.27) and the Xcode Command Line Tools
(`xcode-select --install`), which `go test -race` needs. No cgo is needed to build: SQLite is
`modernc.org/sqlite`, written in pure Go.

```sh
make test                                   # go test -race ./...
make lint                                   # go vet ./... (+ staticcheck if it is on PATH)
go build -o bin/ffmcp-server ./cmd/server
```

Run it by hand (it waits for an MCP client on stdin):

```sh
make run   # go run ./cmd/server -db $PWD/data/league.db -constitution $PWD/data/constitution.docx
```

### Claude Desktop

Add the server to `~/Library/Application Support/Claude/claude_desktop_config.json`, then restart
Claude Desktop. Use **absolute paths**: Claude Desktop starts the server from an unknown working
directory. A relative `-db` or `-constitution` path resolves against the executable's folder, never
the working directory. If the database is missing, the server exits at startup with an error that
names the path it looked for.

```json
{
  "mcpServers": {
    "ffmcp": {
      "command": "/Users/you/src/FFMCP/bin/ffmcp-server",
      "args": [
        "-db", "/Users/you/src/FFMCP/data/league.db",
        "-constitution", "/Users/you/src/FFMCP/data/constitution.docx"
      ]
    }
  }
}
```

If `constitution.docx` is missing, the server still starts. The constitution resource and the
`rules_question` prompt are just left out.

**Windows** (the main dev machine has no `make`): run the `go` commands above directly, build to
`bin\ffmcp-server.exe`, and use Windows paths in `%APPDATA%\Claude\claude_desktop_config.json`.

## Data

`data/league.db` is built by a separate pipeline, `cmd/sync` (`full`, `current`, `rebuild`, `verify`).
It pulls raw Sleeper payloads (bronze), normalises them (silver), and adds `v_*` gold views on top.
Manager identities are merged across Sleeper accounts in `config/league.json`, so every query groups
by a canonical `manager_id`. The 2020 season was a separate supplemental league, so it isn't part of
the main history. The server opens the database read-only and reports how fresh the data is in
`league://seasons` → `data_as_of`.

## What the server exposes

Defaults everywhere: regular season only, completed games only (PENDING and bye weeks never count),
ties count as half a win. Names are resolved by canonical name, Sleeper display name or username,
ignoring case. An ambiguous name returns the candidates and never a guess. Lists are capped at 25
and say when they were cut. Bad input comes back as a tool error (`IsError`) with a message the model
can act on.

### Tools

| Tool | Answers | Inputs and defaults | Example question |
|---|---|---|---|
| `resolve_manager` | Which manager a name means | `name` (required). One match → `manager_id`; several → `candidates`; none → error listing managers | "How has mikey2019 done against Dave?" |
| `query_game_splits` | A manager's record and average PF/PA under filters, plus the matching games | `manager` (required); `season_from`, `season_to`, `scope` (regular\|playoffs\|all, default regular), `week`, `after_result` (W\|L, previous game in the same season), `max_margin`, `opponent` | "What's Michael's record in the game after a loss?" |
| `get_head_to_head` | Who does best against a manager, or one pairing's record and every game | `manager` (required); `opponent`; `scope` (default regular). No opponent → one row per opponent, best for the opponent first | "Who does best against Michael?" |
| `get_leaderboard` | Who is best or worst at something across the league | `metric` (required): `ppg`, `best_season_pf`, `win_pct`, `luck`, `points_left_on_table`, `bottom_half_finishes`, `close_game_win_pct`; `season_from`, `season_to`, `limit` (default 10, max 100), `close_margin` (default 5.0) | "Who scores the most points per game?" |
| `get_keeper_history` | Who kept which player, what round it cost and how many points the keeper scored that season | `manager`, `player` (both optional; default lists every keeper). `player` is a player_id or full or partial name, matched only against kept players; ambiguous → error listing candidates. Main league only; at most 25 rows, `truncated` says when more existed | "How many times has Lamar Jackson been kept?" |
| `get_waiver_activity` | Who bids, spends and loses the most on waivers, and who overpays | `season` (optional; default every season). One row per manager with a roster in those seasons: bids placed, waivers won, waivers lost (outbid by another owner), `failed_other` (roster full, over budget, a locked drop), FAAB spent, contested wins, total overbid. `claims`: each won waiver with its runner-up (highest outbid bid not above the winning bid), overbid and bidders (the winner plus the bids it beat); uncontested → no overbid. Unknown season → error listing seasons. Main league only; at most 25 rows per list, `managers_truncated` and `truncated` say when more existed | "Who overpaid the most on waivers in 2025?" |
| `get_draft_report` | Draft questions: who has been drafted by the most managers, who finds hits late, who gets value at each position, and who has the most draft regret | `report` (required): `most_drafted` (distinct managers, times drafted, seasons, who drafted him), `late_hits` (per manager: picks after `after_round`, default 8, that reached the weekly-starter line at their position among that season's drafted players: teams × the league's starting slots, so top 24 RB/WR and top 12 QB/TE; `hit_rank` overrides it), `position_value` (per position and manager: actual minus expected points, where the k-th player drafted at a position is expected to score what the k-th best finisher scored; deltas sum to 0 per season and position) or `misses` (per manager: picks outscored by a same-position player drafted later that season, miss rate, total regret and regret per pick, and the biggest miss). `season_from`, `season_to`, `position`, `include_keepers` (default false), `limit` (default 10, max 100). A pick is worth the player's regular-season points that season on any team in the league; unrostered weeks aren't in the data. `late_hits` leaves out K and DEF unless `position` names one. Main league only | "Which manager has the most hits after round 8?" · "Who has the most draft regret?" |
| `get_constitution` | What the written league rules say (keepers, dues, deadlines, trades). The same text as `league://constitution`, for clients that can't read resources. Only present when the file exists | `section` (optional): part of a heading, ignoring case; returns that heading and everything under it. Omitted → the whole constitution. No match → error listing the headings | "How many times can a player be kept?" |

### Resources

| URI | Type | Contents | Example question |
|---|---|---|---|
| `league://seasons` | `application/json` | Every main-league season: status, team count, playoff teams, scoring rules changed from the previous season, and `data_as_of` | "When did reception scoring change?" |
| `league://constitution` | `text/markdown` | The constitution .docx as markdown, with headings kept. Only present when the file exists | "What is the keeper deadline?" |

### Prompts

| Prompt | Arguments | What it does | Example question |
|---|---|---|---|
| `rivalry_report` | `manager_a`, `manager_b` | Tells the model to call `resolve_manager`, `get_head_to_head` (regular, then `scope: "all"`) and `query_game_splits`, then write a short report | "How has Mike done against Dave?" |
| `rules_question` | `question` | Embeds the constitution. The model must quote the section it relies on, or say plainly that the document doesn't answer. Only present when the file exists | "Can a team keep two players?" |

## Decisions

**No raw SQL tool.** Every tool runs fixed, parameterised queries (SQL lives in each package's
`query.go`), so there's nothing to inject and no schema for the model to get wrong. The domain rules
are in the code, not left to the model: regular season by default, ties count half, PENDING weeks
excluded, group by `manager_id` and never by Sleeper user or roster. A model writing its own SQL
gets these wrong quietly, for example by counting a 0–0 PENDING week as a tie. The cost is that a
question with no tool needs a new tool (see `eval/questions.md` #11 and #15). We accept that.

**No live Sleeper API.** The server answers from one snapshot built by `cmd/sync`. Answers are
deterministic, tests run offline against a hand-written fixture, and there are no rate limits,
timeouts or partial data in the middle of a conversation. Freshness is visible instead of hidden:
`league://seasons` reports `data_as_of`. Refreshing is the pipeline's job.

**No favored/underdog analysis.** That needs projections or betting lines, and the database has
neither. Faking it from past points would sound authoritative and be wrong, so it's out of scope.

**Hardening.** The DB is opened `file:…?mode=ro` with `PRAGMA query_only=ON`. Every tool call or
resource read has a 2-second query timeout. Lists are capped at 25 (100 max where a limit is
offered). Logs go to stderr only, because stdout is the MCP transport. HTTP transport, auth, writes,
embeddings and RAG are deliberately not built.

## How the coding agent was managed

The server was built ticket by ticket by an AI coding agent (Claude Code), with a human approving
each step. Three files kept it on track:

- **`TASKS.md`**: one ticket per prompt, in order, each with a time budget, the exact files it may
  touch, and acceptance criteria taken from the fixture. If a ticket seems to need another file,
  dependency or tool, the agent stops and asks.
- **`AGENTS.md`**: the standing rules. Stack and layout, portability (built on Windows, reviewed on
  macOS), and red/green TDD: write a failing test, commit `[red]`, **stop for human approval**,
  then write the minimum code for `[green]`. There's a stop rule (3 failed attempts → report, never
  weaken a test, `//nolint` or lint config) and the domain rules above.
- **`.claude/settings.json`**: the guardrails, enforced by the tool rather than trusted to the
  prompt. The sync pipeline, migrations, `config/`, `data/` and `.claude/` can't be edited. `go get`,
  `go mod`, commits, and edits to `testdata/`, `go.mod`, `AGENTS.md` and `TASKS.md` need approval.
  `git push` and `git reset` are denied. A Stop hook (`.claude/hooks/build-check.sh`) won't let the
  agent end a turn while `go build` or `go vet` fails.

Tests don't mock the database. `internal/testutil.OpenFixture` loads the real migrations plus
`testdata/fixture.sql` (4 managers, 2 seasons) into an in-memory SQLite. Every expected value is
worked out by hand in the fixture's EXPECTED block. MCP tests are contract tests: they connect a
real client through the SDK's in-memory transports and call tools by name.

## Evaluation

[`eval/questions.md`](eval/questions.md) has each question from the fixture's EXPECTED block, the
tool chain used, and the answer from a manual client run against the real `data/league.db`. It also
lists where the tools fall short today: no single call finds the league's biggest margin. Stretch
tickets S1 and S2 answered the keeper and waiver questions, and S4 and S5 the draft questions. (`points_left_on_table` used to rank by
career total; Bug 1 made it per game. `get_waiver_activity` used to count every failed claim as a
waiver lost; Bug 3 split out the 223 of 800 that failed for roster or budget reasons. `late_hits`
first counted a top-12 finish at every position, which made nearly every late kicker and defense a
hit; S4b moved it to the weekly-starter line.)
