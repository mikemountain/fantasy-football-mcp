# Evaluation: questions, tool chains and real answers

Manual client run on 2026-12-14 against `data/league.db` (data as of **2026 week 13**).
The client was a throwaway Go program that started `bin/ffmcp-server` over stdio with the
go-sdk `CommandTransport` and made each call below as an MCP client would.

**Rerun after the code-review fixes** (same day, same data, commits `48584f7`–`e2c256f`), using a
throwaway Node stdio client: #2, #3–#8, #10, #14 and the extra checks below were called again.
Only #2 changed; it was wrong before. The rest are unchanged and are noted where the rerun
confirmed something new.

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
**Tool chain:** `get_head_to_head(manager: "mikemountain", opponent: "BigTuna1")`, then the same with `scope: "playoffs"` and `scope: "all"`

**Answer:** Regular season **2-7** (914.52 – 1094.44, −179.92). They have **never met in the
playoffs** (`scope: "playoffs"`, the winners bracket: 0-0). With every bracket (`scope: "all"`)
it is **2-8**: the extra game is a 2024 week 16 losers-bracket loss, 127.78 – 155.78, which is
not a playoff meeting. His biggest win was 127.16 – 99.90 (2023 W14). His biggest loss was
58.22 – 115.70 (2022 W4).

✅ Corrected in the rerun. The first run called the losers-bracket game "the playoff meeting",
because it used `scope: "all"`, and so did the `rivalry_report` prompt. Playoffs means the
winners bracket only; the prompt now asks for `scope: "playoffs"` (commit `f438b77`).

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

**Answer:** Best is **BigTuna1, 12.17 points left per game** (1168.10 over 96 games), then aj4
12.26 and dirkpboom 12.66 (55 games). Worst is **bruncola, 17.07 per game** (1639.02 over 96).
joecarrigan is 5th at 13.27 (544.26 over 41 games).

✅ Fixed in Bug 1. The value used to be the career total, so joecarrigan (41 games) ranked 1st
just because he had played fewer games than everyone else (96). The value is now per completed
game, and each row still reports `total_points_left` and `games`. The fixture now has a stats
test with unequal game counts.

## 7. Who has never finished in the bottom half?
**Tool chain:** `get_leaderboard(metric: "bottom_half_finishes", limit: 13)`

**Answer:** Only **dirkpboom**: 0 bottom-half finishes in 4 completed seasons. aj4 and joecarrigan
have 1 each. jasmin has the most, 5 of 6. 2026 is ignored because it has no final standings yet,
the same as 2026 in the fixture.

✅ Correct for "never". Ranking by the count has the problem #6 used to have: managers with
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

✅ The leaderboard and the splits tool agree for mikemountain (4-3). The rerun after the
close-margin fix (`48584f7`) gives the same answers: no game in the real data, in any bracket,
was decided by exactly 5.00 points (`max_margin` 5 and 5.01 match the same games for every manager).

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
- Bug 2 rerun (commit `02528d4`, Node stdio client): `"3"` and `"10"` → `IsError` listing the 13
  managers (no longer prefix-matching numeric `manager_id`s); exact `manager_id` `"337824281582915584"`
  → `aj4`; exact merged `sleeper_user_id` `"598944073444806656"` → `raviraaaj` (`449340099428085760`).

✅

## 14. Rules question: "Can a team keep two players?"
**Tool chain:** prompt `rules_question(question: "Can a team keep two players?")`, which embeds `league://constitution`

**Answer:** **The constitution does not say how many players a team may keep.** Article VIII
(Draft, Rosters, and Keepers) only covers how keeping works for each player: "A player can be kept
from the previous season's roster up to 3 times…" Each year a player is kept, his draft round moves
one round earlier. Free-agent pickups can be kept for a 7th-round pick.

✅ The prompt embedded the constitution as a resource (12,361 bytes, headings intact). Its
instructions make the model say plainly when the document is silent, which is what happened here.
The rerun after the text-box fix (`17e93c5`) extracts the same 12,361 bytes: the real constitution
has no text boxes.

## 15. Keeper history and waiver overbids
Run on 2026-12-14 after `09635b5` (S1), same data, with a throwaway Node stdio client.

### 15a. Who has been kept more than once? What did mikemountain keep?
**Tool chain:** `get_keeper_history(player: "Lamar Jackson")`, `get_keeper_history(manager: "mikemountain")`

✅ The fixture equivalent is Sam Keeper, kept by Michael in 2025 and 2026 (57.0 and 65.0 points).
In the real league, **Lamar Jackson was kept 3 times**: 2021 by CMPunk019 (round 5, 125.86 points
in 5 weeks with that roster), then 2022 and 2023 by mikemountain (round 4, 231.08; round 3, 320.22).
`player: "Jackson"` gives the same answer, because only one kept player has that name.

mikemountain made **6 keeper picks**: Mark Andrews 2021 (round 13), Lamar Jackson 2022 and 2023,
C.J. Stroud 2024 (round 9), Jaxon Smith-Njigba 2025 (round 7, 319.0) and 2026 (round 6, 278.16
through week 13).

With no filters, the league has **69 keeper picks** (2021 on; none in 2019). The tool shows the
first 25 with `truncated: true` and the note "keepers shows the first 25 of 69 keeper picks".

### 15b. Who spends, loses and overpays the most on waivers?
Run on 2026-12-14 after `408791e` (S2 plus Bug 3), same data, with a throwaway Node stdio client.
The first run, after `73ba6cf` (S2 only), counted every failed claim as lost; see "Bug 3" below.

**Tool chain:** `get_waiver_activity()`, `get_waiver_activity(season: 2025)`, `get_waiver_activity(season: 2026)`

✅ The fixture equivalent is Dave overbidding by 8 on Wade Waiver (his 30 over Chris's 22), while
Chris's uncontested Fred Faab claim has no overbid. In the real league (2019, 2021–2026) there are
**1,664 waiver bids: 864 won, 577 lost to another owner and 223 failed for another reason**
(`failed_other`), across 13 managers. 297 of the 864 won waivers had a runner-up. The claims list
shows the first 25, with `truncated: true` and the note "claims shows the first 25 of 864 won waivers".

- **Most bids:** raviraaaj, 291 (115 won, 123 lost, 53 failed for another reason).
  **Most FAAB spent:** NolanAQ, $6,033.
- **Most waivers lost:** raviraaaj 123, then bruncola 89 and aj4 79. **Most `failed_other`:**
  CMPunk019, 57 of his 227 bids.
- **Highest total overbid:** BigTuna1, $2,382 over 16 contested wins (about $149 each), just ahead
  of raviraaaj ($2,332 over 40) and NolanAQ ($2,234 over 36). The lowest is joecarrigan, $321 over 7.
- **mikemountain:** 73 bids, 39 won, 24 lost, 10 `failed_other`, $4,711 spent, $1,491 overbid over
  18 contested wins.
- **2025:** aj4, raviraaaj, NolanAQ and CMPunk019 each spent the full $1,000 budget.
- **2026 week 1:** CMPunk019 won Jalen Coker at $375 over NolanAQ's $353 (overbid 22, 4 bidders).
  aj4's $91 claim on Emmett Johnson was uncontested, so it has no `overbid` key.
- **Cross-check:** read-only SQL confirms that FAAB spent equals `season_teams.waiver_budget_used`
  for every manager-season.

**Bug 3 (fixed in `408791e`).** Sleeper records why a claim failed, and the first S2 run ignored it
(⚠️ then).
- Of the 800 failed bids, read-only SQL counts 577 that lost to another owner. 213 failed because
  the roster would be too full, 9 were over budget, and 1 tried to drop a player whose game had
  started. The first run reported all 800 as `waivers_lost`; the re-run reports 577 lost and 223
  `failed_other`, matching the SQL.
- In 17 of the 310 claims that had a runner-up, the runner-up was a roster failure. Counting only
  bids that lost to another owner, 13 became uncontested (raviraaaj 3, aj4 1, CMPunk019 8,
  bruncola 1) and 2 changed overbid. Contested wins went from 310 to 297, as predicted.
- 52 failed bids were above the winning bid, and all were roster or budget failures. They were
  never runners-up, before or after the fix.
- One auction has two winners: player 4037 in 2025 week 13, claimed at $1 and again at $125. Both
  claims are listed. `bidders` now counts only the bids each winner beat, so neither counts the
  other.

## 16. Draft questions
Run on 2026-12-14 after `195cb86` (S4 and S4b), same data (2026 is in progress through week 13).
The client was a throwaway Go program that started the built server over stdio with the go-sdk
`CommandTransport`. A pick's value is the player's regular-season points that season on any team in
the league. Main league only: 2019 and 2021–2026, 12 teams, 14–15 rounds, keepers left out.

### 16a. Which player has been drafted by the most managers?
**Tool chain:** `get_draft_report(report: "most_drafted", limit: 12)`

✅ The fixture equivalent is Ryan Runner, drafted by Michael in 2025 and Chris in 2026. In the real
league, **no player has been drafted by more than 6 different managers**, and 10 players share that
mark. Five of them were drafted in all 7 seasons, by 6 managers: **Baker Mayfield, Chris Godwin Jr.,
George Kittle, Patrick Mahomes and Tony Pollard**. The other five were drafted 6 times by 6 different
managers: A.J. Brown, Dak Prescott, Jalen Hurts, Kyle Pitts Sr. and Mark Andrews. Aaron Jones Sr.
and Christian McCaffrey were also drafted 7 times, but by 5 managers. The tool shows 12 of the 468
players drafted, with `truncated: true`.

### 16b. Which manager has the most hits after round 8?
**Tool chain:** `get_draft_report(report: "late_hits", after_round: 8, limit: 20)`

✅ The fixture equivalent: with `after_round: 2` and `hit_rank: 2`, Daniel (Wes Late, WR1) and Dave
(Larry Late, RB1) have 1 hit each and Chris has none. In the real league a hit is a pick in round 9
or later that reached the weekly-starter line among that season's drafted players: top 24 RB and
WR, top 12 QB and TE. K and DEF are left out (`excluded_positions`).
- **Most hits:** BigTuna1, **14 of 42 late picks** (.333): for example Brian Thomas Jr. (2024 round
  9, WR5), Isaiah Likely (2026 round 9, TE2) and Courtland Sutton twice. Then bruncola 13 of 39
  (.333; Brock Purdy 2023 round 9 QB4, Raheem Mostert 2023 round 12 RB2) and aj4 11 of 35.
- **Fewest:** raviraaaj, 6 of 37. joecarrigan has the best rate (5 of 12, .417) over the
  fewest late picks.
- **By position:** 42 WR, 19 RB, 21 QB and 34 TE hits. These match the read-only SQL in S4b.

**Hit rule changed in S4b.** The first S4 run counted a hit as top 12 among drafted players at every
position. Because about 11 kickers and 5 defenses are drafted a season, read-only SQL counted 70 of
74 late kickers and 35 of 36 late defenses as hits, against 8 of 130 late RBs and 11 of 170 late
WRs (⚠️ then). Ranking against every rostered player
didn't fix it: late kickers would still hit 69% of the time. The rule now uses the league's starting
slots. Superflex slots (2019–2023) are not counted, so QBs use the top-12 line in every season.

### 16c. Who gets the most value from their picks at each position?
Run on 2026-12-14 after `5d06f8b` (S5), same data and client. Keepers left out, every season.

**Tool chain:** `get_draft_report(report: "position_value", position: "RB", limit: 20)`, then
`get_draft_report(report: "position_value", limit: 100)` for every position.

✅ The fixture equivalent (2025): at RB Dave is +22.5 a pick (Larry Late, drafted 4th of 4 RBs,
finished 1st), Michael −15 and Chris −30. At WR Daniel is +15, Chris −5 and Michael −25.
In the real league, a pick's delta is its points minus what the player finishing at its draft rank
(among that season's drafted players at the position) scored.
- **RB (371 picks):** bruncola is best at **+11.42 a pick** over 32 picks, then mikemountain +10.40
  (37) and mnquick +10.26 (28). CMPunk019 is worst at **−28.90** over 31 picks.
- **WR (394):** BigTuna1 +10.27 (33 picks) is best and Wdalewyn −13.64 (32) worst.
- **QB (176):** CMPunk019 +44.83 (13) is best and joecarrigan −68.35 (4) worst.
- **TE, K, DEF:** joecarrigan TE +95.87, aj4 K +18.46 and jasmin DEF +54.33 are best.
- **Check:** at every position the managers' `total_delta` values sum to 0, as they must. For RB,
  +1544.96 and −1544.96. The full report has 77 rows (13 managers, 12 at DEF), so the default limit
  of 10 truncates it.

⚠️ Rows are sorted by average, so a manager with few picks at a position can lead it on a small
sample: joecarrigan's TE and QB rows rest on 3 and 4 picks, and jasmin's DEF row on 3. Read
`picks` alongside `avg_delta`. 2026 points run only through week 13.

### 16d. Who has the most draft regret?
**Tool chain:** `get_draft_report(report: "misses", limit: 20)`

✅ The fixture equivalent (2025): Michael has 25.00 regret a pick (Walt Slot → Wes Late 35, Ryan
Runner → Larry Late 15), then Chris 18.33, Dave 11.67 and Daniel 1.67. Chris has the biggest single
miss: Rex Rusher → Larry Late, 45.
In the real league:
- **Most regret per pick:** raviraaaj, **79.25** (85 misses in 98 picks). His biggest miss was
  Ben Roethlisberger (2019 round 5, 11.74 points) with Lamar Jackson going 4 picks later (322.98).
  NolanAQ 77.51 and Wdalewyn 77.19 follow.
- **Least:** dirkpboom, **63.10** (46 of 57), with aj4 66.89 and bruncola 67.23 just above.
- **Biggest single misses:** Roethlisberger → Lamar Jackson 311.24, Cam Newton → Lamar Jackson
  308.30 (mnquick, also 2019 round 5), and Christian McCaffrey → Saquon Barkley 266.70 (CMPunk019,
  2024, pick 2 vs pick 9).
- **Check:** 1,167 picks in total, the same as the per-position runs added up.

⚠️ Almost every pick is a miss under this rule: 957 of 1,167, or 82% (QB 77%, RB 86%, WR 87%, TE 68%,
K 69%, DEF 81%). With about 50 players drafted at RB and at WR each season, someone drafted later
nearly always scores more. `regret_per_pick` ranks managers; `misses` and `miss_rate` hardly
separate them. Injuries dominate the biggest misses (Roethlisberger 2019, McCaffrey 2024, Aaron
Rodgers 2023 at 0 points), so this measures outcomes, not decisions. K and DEF are included and
carry less regret a pick (35.5 and 42.1, against 87.4 at RB). 2026 is partial.

---

## Error paths checked in the same run
| Call | Result |
|---|---|
| `query_game_splits(manager: "mikemountain", week: 0)` | `IsError`: "week must be 1 or more, got 0; omit week to include every week" |
| `get_head_to_head(manager: "mikemountain", scope: "x")` | `IsError`: "scope "x" is not valid: use regular (default), playoffs or all" |
| `get_leaderboard(metric: "most_trades")` | `IsError` listing the 7 valid metrics |
| `resolve_manager(name: "Zed")` | `IsError` listing the 13 managers |
| `query_game_splits(manager: "mikemountain", opponent: "Mike")` (rerun) | `IsError`: "opponent "Mike" is the same manager as manager "mikemountain" (mikemountain): omit opponent to see every game, or name someone else" |
| `resolve_manager(name: "3")` / `resolve_manager(name: "10")` (Bug 2 rerun) | `IsError` listing the 13 managers (numeric ID prefixes no longer match) |
| `get_keeper_history(player: "Ja")` (S1) | `IsError` listing 6 kept players with their ids (Ja'Marr Chase … Lamar Jackson) |
| `get_keeper_history(player: "Patrick Mahomes")` (S1) | `IsError`: never kept or misspelt, listing the first 25 of 43 kept players "and 18 more" |
| `get_keeper_history(manager: "j")` (S1) | `IsError`: matches jasmin and joecarrigan |
| `get_keeper_history(manager: "mikemountain", player: "Derrick Henry")` (S1) | Not an error: 0 rows, note "mikemountain never kept Derrick Henry" |
| `get_waiver_activity(season: 2020)` (S2) | `IsError`: "the league has no season 2020", listing 2019 and 2021–2026 (2020 is the supplemental league, which the tool leaves out) |
| `get_waiver_activity(season: 1999)` (S2) | `IsError` listing the same 7 seasons |
| `get_draft_report(report: "nope")` (S4) | `IsError`: "report "nope" is not valid: use one of most_drafted, late_hits" |
| `get_draft_report(report: "late_hits", position: "XX")` (S4) | `IsError` listing QB, RB, WR, TE, K, DEF |
| `get_draft_report(report: "late_hits", after_round: 14, season_from: 2025)` (S4) | Not an error: 0 rows, note "no picks after round 14 match these filters (the drafts go to round 14); lower after_round" |
| `get_draft_report(report: "nope")` (S5 rerun) | `IsError`: "report "nope" is not valid: use one of most_drafted, late_hits, position_value, misses" |
| `get_draft_report(report: "position_value", season_from: 2026, season_to: 2025)` (S5) | `IsError`: "season_from (2026) is after season_to (2025): swap them or omit one" |
| `get_draft_report(report: "misses", season_from: 2030)` (S5) | Not an error: 0 rows, note "no draft picks match these filters; check season_from/season_to and position" |

## Also seen
- `query_game_splits(manager: "mikemountain", scope: "playoffs")`: **9-0** in winners-bracket games
  (weeks 15–17 of 2021, 2023 and 2025).
- Rerun, `after_result` with `scope: "playoffs"`: **9-0 after a win, 0-0 after a loss**. Each
  season's first playoff game (week 15) now looks back to the week-14 regular-season game, a win in
  2021, 2023 and 2025 (commit `bb13373`). Before the fix, week 15 had no previous game, so
  "after a win" would have shown only 6 games.
- `rivalry_report(manager_a: "mikemountain", manager_b: "BigTuna1")` returned instructions that name
  `resolve_manager`, `get_head_to_head` and `query_game_splits`, which are the registered names.
  In the rerun, step 2 asks for `scope = "playoffs"` (winners bracket only) for playoff meetings.
- Rerun, leaderboards (#3–#7, #10): every value and order is unchanged. Rows that show the same
  value share a rank (e.g. close games: mnquick and raviraaaj, both .538, are both 5th).
