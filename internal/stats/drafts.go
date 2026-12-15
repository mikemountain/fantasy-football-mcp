package stats

import (
	"cmp"
	"slices"
)

// DraftPick is one draft pick with the value it produced: the player's
// regular-season points that season on any roster in the league.
type DraftPick struct {
	Season    int
	Teams     int // teams in that season's draft
	Round     int
	PickNo    int // overall pick number in the draft
	ManagerID string
	Manager   string
	PlayerID  string
	Player    string
	Position  string
	IsKeeper  bool
	// StarterSlots is the league's starting slots for Position that season
	// (FLEX and SUPER_FLEX not counted).
	StarterSlots int
	Points       float64
}

// RankedPick is a DraftPick with its place among the picks at the same
// position in the same season.
type RankedPick struct {
	DraftPick
	DraftRank  int // 1 = the first player drafted at this position this season
	FinishRank int // 1 = the most points among drafted players at this position this season
}

// RankDraftPicks ranks every pick within its season and position, by draft
// order and by points. Ties in points go to the earlier pick. The result is in
// season and pick order.
func RankDraftPicks(picks []DraftPick) []RankedPick {
	if len(picks) == 0 {
		return nil
	}
	ranked := make([]RankedPick, len(picks))
	for i, p := range picks {
		ranked[i] = RankedPick{DraftPick: p}
	}
	slices.SortStableFunc(ranked, func(a, b RankedPick) int {
		return cmp.Or(cmp.Compare(a.Season, b.Season), cmp.Compare(a.PickNo, b.PickNo))
	})

	type group struct {
		season   int
		position string
	}
	groups := map[group][]int{} // indexes into ranked, in pick order
	for i, r := range ranked {
		g := group{r.Season, r.Position}
		groups[g] = append(groups[g], i)
		ranked[i].DraftRank = len(groups[g])
	}
	for _, idx := range groups {
		byPoints := slices.Clone(idx)
		slices.SortStableFunc(byPoints, func(a, b int) int {
			// More points first; equal points keep pick order (the stable sort).
			return cmp.Compare(ranked[b].Points, ranked[a].Points)
		})
		for rank, i := range byPoints {
			ranked[i].FinishRank = rank + 1
		}
	}
	return ranked
}

// DraftedPlayer is how often one player was drafted.
type DraftedPlayer struct {
	PlayerID  string
	Player    string
	Position  string
	Managers  int      // distinct managers who drafted him
	Times     int      // picks spent on him
	Seasons   []int    // seasons he was drafted, ascending (repeats when drafted twice in one season)
	DraftedBy []string // manager names in season and pick order, one per pick
}

// MostDrafted counts picks per player: distinct managers first, then times
// drafted, then name.
func MostDrafted(picks []DraftPick) []DraftedPlayer {
	if len(picks) == 0 {
		return nil
	}
	ordered := slices.Clone(picks)
	slices.SortStableFunc(ordered, func(a, b DraftPick) int {
		return cmp.Or(cmp.Compare(a.Season, b.Season), cmp.Compare(a.PickNo, b.PickNo))
	})

	var out []DraftedPlayer
	index := map[string]int{}                // player id -> position in out
	managers := map[string]map[string]bool{} // player id -> manager ids
	for _, p := range ordered {
		i, ok := index[p.PlayerID]
		if !ok {
			i = len(out)
			index[p.PlayerID] = i
			managers[p.PlayerID] = map[string]bool{}
			out = append(out, DraftedPlayer{PlayerID: p.PlayerID, Player: p.Player, Position: p.Position})
		}
		d := &out[i]
		d.Times++
		d.Seasons = append(d.Seasons, p.Season)
		d.DraftedBy = append(d.DraftedBy, p.Manager)
		managers[p.PlayerID][p.ManagerID] = true
		d.Managers = len(managers[p.PlayerID])
	}
	slices.SortStableFunc(out, func(a, b DraftedPlayer) int {
		return cmp.Or(
			cmp.Compare(b.Managers, a.Managers),
			cmp.Compare(b.Times, a.Times),
			cmp.Compare(a.Player, b.Player),
			cmp.Compare(a.PlayerID, b.PlayerID),
		)
	})
	return out
}

// LateHitOptions configures LateHits.
type LateHitOptions struct {
	AfterRound int // late picks are in rounds after this one
	// HitRank: a hit finishes in the top HitRank at its position. 0 = the weekly
	// starter line, Teams × max(StarterSlots, 1), for each pick.
	HitRank int
}

// ManagerLateHits is one manager's late-round record.
type ManagerLateHits struct {
	ManagerID string
	Name      string
	LatePicks int
	Hits      int
	HitRate   float64 // Hits / LatePicks
	HitPicks  []RankedPick
}

// LateHits ranks all picks (RankDraftPicks), then counts each manager's picks
// in rounds after AfterRound and how many finished in the top HitRank at their
// position (by default the weekly-starter line, Teams × max(StarterSlots, 1)).
// A pick with no points is never a hit, whatever its rank. Managers with no
// late picks are left out. Sorted by hits, then hit rate, then name.
func LateHits(picks []DraftPick, opts LateHitOptions) []ManagerLateHits {
	var out []ManagerLateHits
	index := map[string]int{} // manager id -> position in out
	for _, r := range RankDraftPicks(picks) {
		if r.Round <= opts.AfterRound {
			continue
		}
		i, ok := index[r.ManagerID]
		if !ok {
			i = len(out)
			index[r.ManagerID] = i
			out = append(out, ManagerLateHits{ManagerID: r.ManagerID, Name: r.Manager})
		}
		m := &out[i]
		m.LatePicks++
		hitRank := opts.HitRank
		if hitRank <= 0 {
			// The weekly-starter line: a position with no slot of its own (only
			// FLEX) still has one starter per team.
			hitRank = r.Teams * max(r.StarterSlots, 1)
		}
		if r.Points > 0 && r.FinishRank <= hitRank {
			m.Hits++
			m.HitPicks = append(m.HitPicks, r)
		}
	}
	for i := range out {
		out[i].HitRate = float64(out[i].Hits) / float64(out[i].LatePicks)
	}
	slices.SortStableFunc(out, func(a, b ManagerLateHits) int {
		return cmp.Or(
			cmp.Compare(b.Hits, a.Hits),
			cmp.Compare(b.HitRate, a.HitRate),
			cmp.Compare(a.Name, b.Name),
			cmp.Compare(a.ManagerID, b.ManagerID),
		)
	})
	return out
}

// ManagerPositionValue is one manager's value over expectation at one position.
// A pick's expected points are what the k-th best finisher at its position
// scored that season, where k is its draft rank; its delta is actual − expected.
type ManagerPositionValue struct {
	Position  string
	ManagerID string
	Name      string
	Picks     int
	Total     float64 // sum of the picks' deltas
	Avg       float64 // Total / Picks
}

// PositionValue sums each manager's deltas per position across seasons.
// Not implemented yet ([red]).
func PositionValue(picks []DraftPick) []ManagerPositionValue {
	return nil
}

// DraftMiss is a pick outscored by a same-position player drafted later that season.
type DraftMiss struct {
	Pick   DraftPick
	Better DraftPick // the highest scorer at the position drafted after Pick
	Regret float64   // Better.Points − Pick.Points
}

// ManagerMisses is one manager's draft regret.
type ManagerMisses struct {
	ManagerID     string
	Name          string
	Picks         int
	Misses        int
	MissRate      float64 // Misses / Picks
	TotalRegret   float64
	RegretPerPick float64    // TotalRegret / Picks
	Biggest       *DraftMiss // nil when the manager has no misses
}

// Misses counts each manager's picks that a later same-position pick outscored.
// Not implemented yet ([red]).
func Misses(picks []DraftPick) []ManagerMisses {
	return nil
}
