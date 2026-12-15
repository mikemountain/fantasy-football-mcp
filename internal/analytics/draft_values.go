package analytics

import "context"

// DraftPickValue is one main-league draft pick with the value it produced.
type DraftPickValue struct {
	LeagueID      string
	Season        int
	Teams         int // teams in the draft
	Round         int
	PickNo        int
	ManagerID     string
	ManagerName   string
	PlayerID      string
	PlayerName    string
	Position      string
	IsKeeper      bool
	Points        float64 // regular-season points that season on any league roster (PENDING weeks excluded)
	WeeksRostered int     // regular-season weeks counted in Points
}

// ListDraftPickValues returns every main-league draft pick, keepers included,
// in season and pick order. Not implemented yet ([red]).
func (r *Repository) ListDraftPickValues(ctx context.Context) ([]DraftPickValue, error) {
	return nil, nil
}
