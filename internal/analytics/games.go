package analytics

import (
	"context"
	"fmt"
)

// ManagerGame is one team_weeks row from one manager's point of view.
type ManagerGame struct {
	Season        int
	Week          int
	GameType      string // regular, winners_bracket, losers_bracket, consolation or bye
	OpponentID    string // empty for a bye
	OpponentName  string
	Result        string // W, L, T, BYE or PENDING
	PointsFor     float64
	PointsAgainst float64
}

// ListManagerGames returns every week of a manager's main-league history (supplemental
// leagues excluded), ordered by season and week. Rows are returned as stored:
// PENDING and BYE weeks are included and left to the caller to exclude.
func (r *Repository) ListManagerGames(ctx context.Context, managerID string) ([]ManagerGame, error) {
	rows, err := r.db.QueryContext(ctx, selectManagerGamesSQL, managerID)
	if err != nil {
		return nil, fmt.Errorf("query manager games: %w", err)
	}
	defer rows.Close()

	var games []ManagerGame
	for rows.Next() {
		var g ManagerGame
		if err := rows.Scan(&g.Season, &g.Week, &g.GameType, &g.OpponentID, &g.OpponentName,
			&g.Result, &g.PointsFor, &g.PointsAgainst); err != nil {
			return nil, fmt.Errorf("scan manager game: %w", err)
		}
		games = append(games, g)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("query manager games: %w", err)
	}
	return games, nil
}
