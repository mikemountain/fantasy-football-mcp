package stats_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"ffmcp/internal/stats"
)

// pick builds a non-keeper pick in a 4-team draft. IDs are derived from the
// names; the round is worked out from pickNo (4 picks a round).
func pick(season, pickNo int, manager, player, pos string, points float64) stats.DraftPick {
	return stats.DraftPick{
		Season: season, Teams: 4, Round: (pickNo-1)/4 + 1, PickNo: pickNo,
		ManagerID: "mgr_" + strings.ToLower(manager), Manager: manager,
		PlayerID: "p_" + strings.ToLower(strings.ReplaceAll(player, " ", "_")), Player: player,
		Position: pos, Points: points,
	}
}

// fixture2025 is the 2025 draft from testdata/fixture.sql without the keeper:
// see the "Draft analysis" EXPECTED block there.
func fixture2025() []stats.DraftPick {
	return []stats.DraftPick{
		pick(2025, 1, "Michael", "Ryan Runner", "RB", 60),
		pick(2025, 2, "Dave", "Quinn Passer", "QB", 90),
		pick(2025, 3, "Daniel", "Wally Wideout", "WR", 50),
		pick(2025, 4, "Chris", "Rex Rusher", "RB", 30),
		pick(2025, 5, "Chris", "Willy Wing", "WR", 45),
		pick(2025, 6, "Daniel", "Quentin Arm", "QB", 70),
		pick(2025, 7, "Dave", "Ricky Reserve", "RB", 40),
		pick(2025, 8, "Michael", "Walt Slot", "WR", 20),
		pick(2025, 10, "Dave", "Larry Late", "RB", 75),
		pick(2025, 11, "Daniel", "Wes Late", "WR", 55),
		pick(2025, 12, "Chris", "Quincy Backup", "QB", 30),
	}
}

// rankKey renders a ranked pick as "season pick player pos draftRank/finishRank".
func rankKey(r stats.RankedPick) string {
	return fmt.Sprintf("%d %d %s %s %d/%d", r.Season, r.PickNo, r.Player, r.Position, r.DraftRank, r.FinishRank)
}

func TestRankDraftPicks(t *testing.T) {
	tests := []struct {
		name  string
		picks []stats.DraftPick
		want  []string
	}{
		{
			name:  "no picks",
			picks: nil,
			want:  nil,
		},
		{
			// RB finish: Larry 75, Ryan 60, Ricky 40, Rex 30.
			// QB finish: Quinn 90, Quentin 70, Quincy 30.
			// WR finish: Wes 55, Wally 50, Willy 45, Walt 20.
			name:  "fixture 2025: ranked within each position",
			picks: fixture2025(),
			want: []string{
				"2025 1 Ryan Runner RB 1/2",
				"2025 2 Quinn Passer QB 1/1",
				"2025 3 Wally Wideout WR 1/2",
				"2025 4 Rex Rusher RB 2/4",
				"2025 5 Willy Wing WR 2/3",
				"2025 6 Quentin Arm QB 2/2",
				"2025 7 Ricky Reserve RB 3/3",
				"2025 8 Walt Slot WR 3/4",
				"2025 10 Larry Late RB 4/1",
				"2025 11 Wes Late WR 4/1",
				"2025 12 Quincy Backup QB 3/3",
			},
		},
		{
			// Equal points: the earlier pick finishes ahead.
			name: "tie in points goes to the earlier pick",
			picks: []stats.DraftPick{
				pick(2025, 1, "Michael", "Alpha", "RB", 50),
				pick(2025, 2, "Dave", "Bravo", "RB", 50),
				pick(2025, 3, "Daniel", "Charlie", "RB", 80),
			},
			want: []string{
				"2025 1 Alpha RB 1/2",
				"2025 2 Bravo RB 2/3",
				"2025 3 Charlie RB 3/1",
			},
		},
		{
			// Each season ranks on its own, and the output is in season then pick order
			// whatever order the input came in.
			name: "seasons are ranked separately",
			picks: []stats.DraftPick{
				pick(2026, 1, "Dave", "Alpha", "RB", 10),
				pick(2025, 2, "Michael", "Bravo", "RB", 20),
				pick(2025, 1, "Chris", "Alpha", "RB", 30),
				pick(2026, 2, "Chris", "Bravo", "RB", 40),
			},
			want: []string{
				"2025 1 Alpha RB 1/1",
				"2025 2 Bravo RB 2/2",
				"2026 1 Alpha RB 1/2",
				"2026 2 Bravo RB 2/1",
			},
		},
		{
			// A player with no rostered weeks scores 0 and finishes last.
			name: "zero points finishes last",
			picks: []stats.DraftPick{
				pick(2025, 1, "Michael", "Never Rostered", "TE", 0),
				pick(2025, 2, "Dave", "Started", "TE", 12),
			},
			want: []string{
				"2025 1 Never Rostered TE 1/2",
				"2025 2 Started TE 2/1",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := stats.RankDraftPicks(tt.picks)
			var keys []string
			for _, r := range got {
				keys = append(keys, rankKey(r))
			}
			if !slices.Equal(keys, tt.want) {
				t.Errorf("RankDraftPicks:\n got  %q\n want %q", keys, tt.want)
			}
		})
	}
}

// draftedKey renders a drafted player as "player managers/times seasons by".
func draftedKey(d stats.DraftedPlayer) string {
	return fmt.Sprintf("%s %d/%d %v %v", d.Player, d.Managers, d.Times, d.Seasons, d.DraftedBy)
}

func TestMostDrafted(t *testing.T) {
	tests := []struct {
		name  string
		picks []stats.DraftPick
		want  []string
	}{
		{
			name:  "no picks",
			picks: nil,
			want:  nil,
		},
		{
			// Ryan: Michael 2025, Chris 2026 -> 2 managers.
			// Quinn: Dave twice -> 1 manager, 2 times, ahead of the one-time picks.
			// The rest: 1/1, by name.
			name: "distinct managers, then times, then name",
			picks: append(fixture2025(),
				pick(2026, 2, "Dave", "Quinn Passer", "QB", 0),
				pick(2026, 4, "Chris", "Ryan Runner", "RB", 0),
			),
			want: []string{
				"Ryan Runner 2/2 [2025 2026] [Michael Chris]",
				"Quinn Passer 1/2 [2025 2026] [Dave Dave]",
				"Larry Late 1/1 [2025] [Dave]",
				"Quentin Arm 1/1 [2025] [Daniel]",
				"Quincy Backup 1/1 [2025] [Chris]",
				"Rex Rusher 1/1 [2025] [Chris]",
				"Ricky Reserve 1/1 [2025] [Dave]",
				"Wally Wideout 1/1 [2025] [Daniel]",
				"Walt Slot 1/1 [2025] [Michael]",
				"Wes Late 1/1 [2025] [Daniel]",
				"Willy Wing 1/1 [2025] [Chris]",
			},
		},
		{
			// Three managers once each beat one manager three times.
			name: "more managers beats more picks",
			picks: []stats.DraftPick{
				pick(2023, 1, "Dave", "Loyal", "WR", 0),
				pick(2024, 1, "Dave", "Loyal", "WR", 0),
				pick(2025, 1, "Dave", "Loyal", "WR", 0),
				pick(2023, 2, "Dave", "Journeyman", "WR", 0),
				pick(2024, 2, "Chris", "Journeyman", "WR", 0),
				pick(2025, 2, "Michael", "Journeyman", "WR", 0),
			},
			want: []string{
				"Journeyman 3/3 [2023 2024 2025] [Dave Chris Michael]",
				"Loyal 1/3 [2023 2024 2025] [Dave Dave Dave]",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var keys []string
			for _, d := range stats.MostDrafted(tt.picks) {
				keys = append(keys, draftedKey(d))
			}
			if !slices.Equal(keys, tt.want) {
				t.Errorf("MostDrafted:\n got  %q\n want %q", keys, tt.want)
			}
		})
	}
}

// lateKey renders a manager's late hits as "name hits/late rate [player rank, ...]".
func lateKey(m stats.ManagerLateHits) string {
	var hits []string
	for _, h := range m.HitPicks {
		hits = append(hits, fmt.Sprintf("%s %s%d", h.Player, h.Position, h.FinishRank))
	}
	return fmt.Sprintf("%s %d/%d %.3f %v", m.Name, m.Hits, m.LatePicks, m.HitRate, hits)
}

func TestLateHits(t *testing.T) {
	tests := []struct {
		name  string
		picks []stats.DraftPick
		opts  stats.LateHitOptions
		want  []string
	}{
		{
			name:  "no picks",
			picks: nil,
			opts:  stats.LateHitOptions{AfterRound: 2, HitRank: 2},
			want:  nil,
		},
		{
			// Round 3: Larry RB1 (hit), Wes WR1 (hit), Quincy QB3 (not top 2).
			// Michael has no round-3 pick here, so he is left out.
			// Daniel and Dave tie on hits and rate: name order.
			name:  "fixture 2025, after round 2, top 2",
			picks: fixture2025(),
			opts:  stats.LateHitOptions{AfterRound: 2, HitRank: 2},
			want: []string{
				"Daniel 1/1 1.000 [Wes Late WR1]",
				"Dave 1/1 1.000 [Larry Late RB1]",
				"Chris 0/1 0.000 []",
			},
		},
		{
			// HitRank 0 means the draft's team count (4): Quincy's QB3 is a hit.
			name:  "hit rank defaults to teams",
			picks: fixture2025(),
			opts:  stats.LateHitOptions{AfterRound: 2},
			want: []string{
				"Chris 1/1 1.000 [Quincy Backup QB3]",
				"Daniel 1/1 1.000 [Wes Late WR1]",
				"Dave 1/1 1.000 [Larry Late RB1]",
			},
		},
		{
			// Rounds 2 and 3. Finish ranks still use every pick at the position.
			//   Chris:   Willy WR3 (no), Quincy QB3 (no)          -> 0/2
			//   Daniel:  Quentin QB2 (hit), Wes WR1 (hit)         -> 2/2
			//   Dave:    Ricky RB3 (no), Larry RB1 (hit)          -> 1/2
			//   Michael: Walt WR4 (no)                            -> 0/1
			// Chris and Michael tie on 0 hits and 0 rate: name order.
			name:  "after round 1: earlier rounds count too, ranks use every pick",
			picks: fixture2025(),
			opts:  stats.LateHitOptions{AfterRound: 1, HitRank: 2},
			want: []string{
				"Daniel 2/2 1.000 [Quentin Arm QB2 Wes Late WR1]",
				"Dave 1/2 0.500 [Larry Late RB1]",
				"Chris 0/2 0.000 []",
				"Michael 0/1 0.000 []",
			},
		},
		{
			// More hits beats a better rate: 2 of 4 ranks above 1 of 1.
			name: "hits before hit rate",
			picks: []stats.DraftPick{
				pick(2025, 1, "Michael", "Top", "RB", 100),
				pick(2025, 2, "Dave", "Second", "RB", 90),
				pick(2025, 3, "Chris", "Bust", "RB", 0),
				pick(2025, 4, "Chris", "Bust Two", "RB", 0),
				pick(2025, 5, "Chris", "Late Star", "WR", 100),
				pick(2025, 6, "Chris", "Late Star Two", "TE", 100),
				pick(2025, 7, "Dave", "Late Gem", "QB", 100),
				pick(2025, 8, "Chris", "Late Dud", "WR", 1),
				pick(2025, 9, "Chris", "Late Dud Two", "WR", 0),
			},
			// Rounds 2-3 (picks 5-9), HitRank 1: Late Star WR1, Late Star Two TE1 and
			// Late Gem QB1 hit; Late Dud WR2 and Late Dud Two WR3 do not.
			opts: stats.LateHitOptions{AfterRound: 1, HitRank: 1},
			want: []string{
				"Chris 2/4 0.500 [Late Star WR1 Late Star Two TE1]",
				"Dave 1/1 1.000 [Late Gem QB1]",
			},
		},
		{
			// HitRank 0 is the weekly-starter line, teams (4) x max(slots, 1):
			// RB has 2 slots -> top 8; QB has 1 -> top 4; WR has 0 (FLEX only) -> top 4.
			// Rounds 1-2 (picks 1-8): Rb1..Rb8 score 100, 90, ..., 30.
			// Round 3: Late Rb (35) is RB8 -> a hit only because RBs have 2 slots.
			//          Deep Rb (10) is RB10 -> not a hit.
			//          Late Qb is the only QB -> QB1, a hit.
			//          Late Wr is the only WR -> WR1, a hit even with no WR slot.
			name: "default hit rank is teams x starting slots",
			picks: func() []stats.DraftPick {
				var ps []stats.DraftPick
				for i := 1; i <= 8; i++ {
					p := pick(2025, i, "Michael", fmt.Sprintf("Rb%d", i), "RB", float64(110-10*i))
					p.StarterSlots = 2
					ps = append(ps, p)
				}
				lateRb := pick(2025, 9, "Dave", "Late Rb", "RB", 35)
				lateRb.StarterSlots = 2
				deepRb := pick(2025, 10, "Chris", "Deep Rb", "RB", 10)
				deepRb.StarterSlots = 2
				lateQb := pick(2025, 11, "Daniel", "Late Qb", "QB", 10)
				lateQb.StarterSlots = 1
				lateWr := pick(2025, 12, "Michael", "Late Wr", "WR", 5)
				return append(ps, lateRb, deepRb, lateQb, lateWr)
			}(),
			opts: stats.LateHitOptions{AfterRound: 2},
			want: []string{
				"Daniel 1/1 1.000 [Late Qb QB1]",
				"Dave 1/1 1.000 [Late Rb RB8]",
				"Michael 1/1 1.000 [Late Wr WR1]",
				"Chris 0/1 0.000 []",
			},
		},
		{
			// An explicit HitRank applies to every position, whatever its slots:
			// Late is RB2, outside the top 1.
			name: "explicit hit rank ignores slots",
			picks: func() []stats.DraftPick {
				a := pick(2025, 1, "Michael", "Early", "RB", 90)
				a.StarterSlots = 2
				b := pick(2025, 9, "Dave", "Late", "RB", 50)
				b.StarterSlots = 2
				return []stats.DraftPick{a, b}
			}(),
			opts: stats.LateHitOptions{AfterRound: 2, HitRank: 1},
			want: []string{"Dave 0/1 0.000 []"},
		},
		{
			// The only TE drafted is TE1 but never scored: no points is never a hit.
			name: "a pick with no points is never a hit",
			picks: []stats.DraftPick{
				pick(2025, 1, "Michael", "Early", "RB", 50),
				pick(2025, 5, "Dave", "Ghost", "TE", 0),
			},
			opts: stats.LateHitOptions{AfterRound: 1, HitRank: 1},
			want: []string{"Dave 0/1 0.000 []"},
		},
		{
			// A round past the end of the draft leaves nobody.
			name:  "no late picks",
			picks: fixture2025(),
			opts:  stats.LateHitOptions{AfterRound: 8, HitRank: 2},
			want:  nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var keys []string
			for _, m := range stats.LateHits(tt.picks, tt.opts) {
				keys = append(keys, lateKey(m))
			}
			if !slices.Equal(keys, tt.want) {
				t.Errorf("LateHits(%+v):\n got  %q\n want %q", tt.opts, keys, tt.want)
			}
		})
	}
}
