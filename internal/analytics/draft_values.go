package analytics

import (
	"context"
	"fmt"
)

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
	StarterSlots  int     // the league's starting slots for Position that season (FLEX and SUPER_FLEX not counted)
	Points        float64 // regular-season points that season on any league roster (PENDING weeks excluded)
	WeeksRostered int     // regular-season weeks counted in Points
}

// ListDraftPickValues returns every main-league draft pick, keepers included,
// in season and pick order.
func (r *Repository) ListDraftPickValues(ctx context.Context) ([]DraftPickValue, error) {
	rows, err := r.db.QueryContext(ctx, selectDraftPickValuesSQL)
	if err != nil {
		return nil, fmt.Errorf("query draft pick values: %w", err)
	}
	defer rows.Close()

	out := make([]DraftPickValue, 0)
	for rows.Next() {
		var (
			v        DraftPickValue
			isKeeper int
		)
		if err := rows.Scan(
			&v.LeagueID, &v.Season, &v.Teams, &v.Round, &v.PickNo,
			&v.ManagerID, &v.ManagerName, &v.PlayerID, &v.PlayerName, &v.Position,
			&isKeeper, &v.StarterSlots, &v.Points, &v.WeeksRostered,
		); err != nil {
			return nil, fmt.Errorf("scan draft pick value: %w", err)
		}
		v.IsKeeper = isKeeper == 1
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate draft pick values: %w", err)
	}
	return out, nil
}
