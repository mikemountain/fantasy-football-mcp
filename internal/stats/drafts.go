package stats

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
	Points    float64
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
// season and pick order. Not implemented yet ([red]).
func RankDraftPicks(picks []DraftPick) []RankedPick {
	return nil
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
// drafted, then name. Not implemented yet ([red]).
func MostDrafted(picks []DraftPick) []DraftedPlayer {
	return nil
}

// LateHitOptions configures LateHits.
type LateHitOptions struct {
	AfterRound int // late picks are in rounds after this one
	HitRank    int // a hit finishes in the top HitRank at its position; 0 = teams in that draft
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
// position. A pick with no points is never a hit, whatever its rank. Managers
// with no late picks are left out. Sorted by hits, then hit
// rate, then name. Not implemented yet ([red]).
func LateHits(picks []DraftPick, opts LateHitOptions) []ManagerLateHits {
	return nil
}
