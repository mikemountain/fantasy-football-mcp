# Evaluation: questions, tool chains and real answers

Manual client run on 2026-12-14 against `data/league.db` (data as of **2026 week 13**).
The client was a throwaway Go program that started `bin/ffmcp-server` over stdio with the
go-sdk `CommandTransport` and made each call below as an MCP client would.

The questions come from the EXPECTED block of `testdata/fixture.sql`, which is the hand-checked
version of the same questions. The fixture managers (Michael, Dave, Daniel, Chris) don't exist in
the real league, which uses Sleeper usernames. Each question was asked about a real manager instead:

| Fixture name | Stand-in in the real league | Why |
|---|---|---|
| Michael | `mikemountain` | `resolve_manager("Mike")` resolves to him |
| Chris | `mnquick` | lowest points per game (like Chris in the fixture: worst lineups, fewest wins) |
| Michael vs Chris | `mikemountain` vs `BigTuna1` | his most lopsided rivalry |
| "Da" (ambiguous) | "j" | matches `jasmin` and `joecarrigan` |

Defaults that apply unless stated: regular season only, completed games only (PENDING and bye
weeks excluded), ties count half. The 2020 season was a separate supplemental league
("COVIDirty Dozen", `is_supplemental = 1`), so it is excluded everywhere. That is why the
seasons are 2019 and 2021–2026.

Legend: ✅ answered correctly · ⚠️ answered, with a caveat · ❌ not answerable with the current tools.

---

## 1. Who does best against Michael (`mikemountain`)?
**Tool chain:** `resolve_manager(name: "Mike")` → `get_head_to_head(manager: "mikemountain")`

**Answer:** **BigTuna1**: 7-2 against him, +179.92 points. Next are Wdalewyn (5-3, −81.76) and
dirkpboom (3-2, +51.24). The weakest opponent is bruncola (2-6, −116.82). He has 12 opponents,
and the list isn't truncated.

✅ Sorted by the opponent's win %, then point diff, as in the fixture (Dave above Daniel on point diff).

## 2. Michael vs Chris, including playoffs (`mikemountain` vs `BigTuna1`)
**Tool chain:** `get_head_to_head(manager: "mikemountain", opponent: "BigTuna1")`, then the same with `scope: "all"`

**Answer:** Regular season **2-7** (914.52 – 1094.44, −179.92). With playoffs (`scope: "all"`)
**2-8**: the extra game is a 2024 week 16 losers-bracket loss, 127.78 – 155.78.
His biggest win was 127.16 – 99.90 (2023 W14). His biggest loss was 58.22 – 115.70 (2022 W4).

✅ `scope: "all"` adds the playoff meeting, as in the fixture (2-0-1 → including the losers-bracket game).

## 3. Who scores the most and the fewest points per game?
**Tool chain:** `get_leaderboard(metric: "ppg", limit: 13)`

**Answer:** Highest is **joecarrigan, 121.28** (41 games, 2024–2026). Among the managers who've
played all 7 seasons (96 games), the highest is raviraaaj at 117.75, then mikemountain at 116.20.
Lowest is **mnquick, 104.00**.

✅ Matches a direct SQL check (`sum(points)/count(*)` over completed regular-season `team_weeks`):
121.28 / 117.75 / 116.20.

## 4. Highest-scoring season since the scoring change
**Tool chain:** read `league://seasons` (the big change is 2024) → `get_leaderboard(metric: "best_season_pf", season_from: 2024, limit: 5)`

**Answer:** **jasmin, 1856.88 in 2024** (9-5). Next are raviraaaj 1849.70 (2025), aj4 1825.72 (2024),
mikemountain 1777.04 (2025) and BigTuna1 1773.24 (2025). The result says it shows the top 5 of 12.

✅ Matches a direct SQL check: jasmin 2024 1856.88, raviraaaj 2025 1849.70.

## 5. Who is the unluckiest manager?
**Tool chain:** `get_leaderboard(metric: "luck", limit: 13)`

**Answer:** Unluckiest is **joecarrigan, −7** in only 3 seasons, then Wdalewyn −6 and mikemountain −5.
Luckiest is **mnquick, +7**: his finishes beat his scoring rank, which fits him having the league's
lowest PPG. Luck is the sum over seasons of PF rank minus regular-season finish rank.

✅ (In-progress 2026 counts, because its regular-season rank exists.)

## 6. Who sets the best and worst lineups (points left on the table)?
**Tool chain:** `get_leaderboard(metric: "points_left_on_table", limit: 13)`

**Answer from the tool:** Best is **joecarrigan, 544.26**. Worst is **bruncola, 1639.02**.

⚠️ **Caveat:** the metric is a career **total**, not a per-game rate. joecarrigan (41 games) and
dirkpboom (55) rank 1st and 2nd mostly because they played fewer games than everyone else (96).
Per game, the order changes: BigTuna1 12.17, aj4 12.26, dirkpboom 12.66, FlavaFarv 13.16,
joecarrigan 13.27 … bruncola 17.07 is still worst. The fixture couldn't catch this because every
fixture manager played 6 games. This is a **follow-up**: rank by per-game value, or report both.
I didn't fix it in this docs ticket.

## 7. Who has never finished in the bottom half?
**Tool chain:** `get_leaderboard(metric: "bottom_half_finishes", limit: 13)`

**Answer:** Only **dirkpboom**: 0 bottom-half finishes in 4 completed seasons. aj4 and joecarrigan
have 1 each. jasmin has the most, 5 of 6. 2026 is ignored because it has no final standings yet,
the same as 2026 in the fixture.

✅ Correct for "never". The note under #6 also applies to ranking by the count: managers with
fewer seasons have had fewer chances to finish in the bottom half.

## 8. What is Michael's (`mikemountain`'s) record in the game after a loss?
**Tool chain:** `query_game_splits(manager: "mikemountain", after_result: "L")`

**Answer:** **22-19** (.537) in 41 games, 115.94 PF / 116.39 PA on average. The result says the
`games_list` shows 25 of 41 games and that the record covers all of them.

✅ Matches a direct SQL check (`lag(result)` within each season): W 22, L 19.

## 9. Has Chris (`mnquick`) ever won a week 2 game? How does Michael do in week 1?
**Tool chain:** `query_game_splits(manager: "mnquick", week: 2)` · `query_game_splits(manager: "mikemountain", week: 1)`

**Answer:** Yes, mnquick has won in week 2, **2-5** overall (wins in 2021 and 2026).
mikemountain in week 1 is **2-5**: he lost every week 1 from 2019 to 2024 and won in 2025 and 2026.

✅

## 10. Who wins the close games (decided by less than 5 points)?
**Tool chain:** `get_leaderboard(metric: "close_game_win_pct", limit: 13)` · `query_game_splits(manager: "mikemountain", max_margin: 5)`

**Answer:** Best is **aj4, 7-2 (.778)**. Worst is **jasmin, 3-12 (.200)**. FlavaFarv has played the
most close games (16, 8-8). mikemountain is **4-3** in 7 close games, including a
118.80 – 118.74 win over jasmin (2026 W12) and an 89.76 – 89.82 loss to mnquick (2026 W9). There are no regular-season ties in the real data.

✅ The leaderboard and the splits tool agree for mikemountain (4-3).

## 11. What is the biggest single-game margin?
**Tool chain:** `get_head_to_head(manager: <each of the 13 managers>, scope: "all")`, then take the largest `opponent_biggest_win` / `opponent_biggest_loss` margin

**Answer:** **115.48: CMPunk019 173.08 over mnquick 57.60, 2019 week 7** (regular season).
Second is 90.10 (2019 W8, 207.54 – 117.44).

⚠️ **Gap:** this took 13 tool calls. No tool answers "biggest margin in the league" directly.
A model can get there, but a league-wide `biggest_margin` leaderboard metric would be a cheap follow-up.

## 12. When did the scoring rules change?
**Tool chain:** read `league://seasons`

**Answer:** Reception scoring itself (`rec`) never changed. The changes were:
- **2024:** new `rec_fd` +0.5 and `rush_fd` +0.5 (first-down points), new 400-yard passing bonus +2,
  and special-teams fumble recoveries `st_fum_rec` / `def_st_fum_rec` 1 → 2.
- **2025:** new TE premium `bonus_rec_te` +0.5, and `def_4_and_stop` +1.

A change with no `from` value is a new scoring key. `data_as_of` is 2026 week 13.

✅

## 13. Name resolution
**Tool chain:** `resolve_manager`

**Answer:**
- "Mike" → `mikemountain` (`100335396726390784`).
- "j" → **candidates** `jasmin`, `joecarrigan`, with no `manager_id`. It doesn't guess.
- "Michael" and "Zed" → `IsError`: "no manager matches … Managers: BigTuna1, CMPunk019, … Retry
  with one of these names."

✅

## 14. Rules question: "Can a team keep two players?"
**Tool chain:** prompt `rules_question(question: "Can a team keep two players?")`, which embeds `league://constitution`

**Answer:** **The constitution does not say how many players a team may keep.** Article VIII
(Draft, Rosters, and Keepers) only covers how keeping works for each player: "A player can be kept
from the previous season's roster up to 3 times…" Each year a player is kept, his draft round moves
one round earlier. Free-agent pickups can be kept for a 7th-round pick.

✅ The prompt embedded the constitution as a resource (12,361 characters, headings intact). Its
instructions make the model say plainly when the document is silent, which is what happened here.

## 15. Keeper history and waiver overbids
**Tool chain:** none

❌ **Not answerable yet.** The fixture has expected values for these (Sam Keeper kept twice, Dave
overbid 8 on Wade Waiver), but the tools are stretch tickets S1 (`get_keeper_history`) and S2
(`get_waiver_activity`), which aren't built.

---

## Error paths checked in the same run
| Call | Result |
|---|---|
| `query_game_splits(manager: "mikemountain", week: 0)` | `IsError`: "week must be 1 or more, got 0; omit week to include every week" |
| `get_head_to_head(manager: "mikemountain", scope: "x")` | `IsError`: "scope "x" is not valid: use regular (default), playoffs or all" |
| `get_leaderboard(metric: "most_trades")` | `IsError` listing the 7 valid metrics |
| `resolve_manager(name: "Zed")` | `IsError` listing the 13 managers |

## Also seen
- `query_game_splits(manager: "mikemountain", scope: "playoffs")`: **9-0** in winners-bracket games
  (weeks 15–17 of 2021, 2023 and 2025).
- `rivalry_report(manager_a: "mikemountain", manager_b: "BigTuna1")` returned instructions that name
  `resolve_manager`, `get_head_to_head` and `query_game_splits`, which are the registered names.
