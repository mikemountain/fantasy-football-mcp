package normalize

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

type playerIndex struct {
	known     map[string]bool
	positions map[string][]string
}

func newPlayerIndex() *playerIndex {
	return &playerIndex{
		known:     make(map[string]bool),
		positions: make(map[string][]string),
	}
}

func (pi *playerIndex) set(playerID string, positions []string) {
	pi.known[playerID] = true
	if len(positions) > 0 {
		pi.positions[playerID] = positions
	}
}

func (n *Normalizer) normalizePlayers(ctx context.Context) (*playerIndex, int, error) {
	idx := newPlayerIndex()

	raw, found, err := n.loadRawPayload(ctx, "/players/nfl")
	if err != nil {
		return nil, 0, fmt.Errorf("load /players/nfl: %w", err)
	}
	if !found || isNullOrEmptyJSON(raw) {
		// Load any pre-existing players from the table so optimal_points works in tests
		// that seed players directly without a /players/nfl raw payload.
		if err := n.loadExistingPlayerIndex(ctx, idx); err != nil {
			return nil, 0, err
		}
		return idx, 0, nil
	}

	var rawMap map[string]rawPlayer
	if err := json.Unmarshal(raw, &rawMap); err != nil {
		return nil, 0, fmt.Errorf("unmarshal /players/nfl: %w", err)
	}

	keys := make([]string, 0, len(rawMap))
	for k := range rawMap {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	tx, err := n.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, 0, fmt.Errorf("begin players tx: %w", err)
	}
	defer tx.Rollback()

	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO players (
			player_id, full_name, first_name, last_name, position,
			fantasy_positions_json, nfl_team, status, active, is_defense,
			injury_status, age, years_exp, jersey_number, college,
			search_rank, search_full_name
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(player_id) DO UPDATE SET
			full_name              = excluded.full_name,
			first_name             = excluded.first_name,
			last_name              = excluded.last_name,
			position               = excluded.position,
			fantasy_positions_json = excluded.fantasy_positions_json,
			nfl_team               = excluded.nfl_team,
			status                 = excluded.status,
			active                 = excluded.active,
			is_defense             = excluded.is_defense,
			injury_status          = excluded.injury_status,
			age                    = excluded.age,
			years_exp              = excluded.years_exp,
			jersey_number          = excluded.jersey_number,
			college                = excluded.college,
			search_rank            = excluded.search_rank,
			search_full_name       = excluded.search_full_name
	`)
	if err != nil {
		return nil, 0, fmt.Errorf("prepare players upsert: %w", err)
	}
	defer stmt.Close()

	count := 0
	for _, key := range keys {
		p := rawMap[key]
		pid := strings.TrimSpace(key)
		if pid == "" {
			pid = strings.TrimSpace(p.PlayerID)
		}
		if pid == "" {
			continue
		}

		firstName := strings.TrimSpace(p.FirstName)
		lastName := strings.TrimSpace(p.LastName)
		fullName := strings.TrimSpace(p.FullName)
		if fullName == "" {
			fullName = strings.TrimSpace(firstName + " " + lastName)
		}
		if fullName == "" {
			fullName = pid
		}

		pos := strings.TrimSpace(p.Position)
		positions := mergePositions(pos, p.FantasyPositions)

		var fantasyPosJSON any
		if len(p.FantasyPositions) > 0 {
			b, err := json.Marshal(p.FantasyPositions)
			if err != nil {
				return nil, 0, fmt.Errorf("marshal fantasy_positions for player %s: %w", pid, err)
			}
			fantasyPosJSON = string(b)
		}

		activeInt := 0
		if p.Active {
			activeInt = 1
		}
		isDef := 0
		for _, ep := range positions {
			if strings.EqualFold(ep, "DEF") {
				isDef = 1
				break
			}
		}

		if _, err := stmt.ExecContext(ctx,
			pid,
			fullName,
			nullIfEmpty(firstName),
			nullIfEmpty(lastName),
			nullIfEmpty(pos),
			fantasyPosJSON,
			nullIfEmpty(p.Team),
			nullIfEmpty(p.Status),
			activeInt,
			isDef,
			nullIfEmpty(p.InjuryStatus),
			p.Age.Ptr(),
			p.YearsExp.Ptr(),
			p.Number.Ptr(),
			nullIfEmpty(p.College),
			p.SearchRank.Ptr(),
			nullIfEmpty(p.SearchFullName),
		); err != nil {
			return nil, 0, fmt.Errorf("upsert player %s: %w", pid, err)
		}

		idx.set(pid, positions)
		count++
	}

	if err := tx.Commit(); err != nil {
		return nil, 0, fmt.Errorf("commit players tx: %w", err)
	}

	return idx, count, nil
}

func (n *Normalizer) loadExistingPlayerIndex(ctx context.Context, idx *playerIndex) error {
	rows, err := n.db.QueryContext(ctx, `SELECT player_id, position, fantasy_positions_json FROM players`)
	if err != nil {
		return fmt.Errorf("query existing players: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var pid string
		var pos, fposJSON sql.NullString
		if err := rows.Scan(&pid, &pos, &fposJSON); err != nil {
			return fmt.Errorf("scan existing player: %w", err)
		}
		var fpos []string
		if fposJSON.Valid && strings.TrimSpace(fposJSON.String) != "" {
			_ = json.Unmarshal([]byte(fposJSON.String), &fpos)
		}
		idx.set(pid, mergePositions(pos.String, fpos))
	}
	return rows.Err()
}

func ensurePlayerInTx(
	ctx context.Context,
	tx *sql.Tx,
	idx *playerIndex,
	playerID string,
	fallbackName string,
	fallbackPos string,
	fallbackTeam string,
) error {
	pid := strings.TrimSpace(playerID)
	if pid == "" || idx.known[pid] {
		return nil
	}
	name := strings.TrimSpace(fallbackName)
	if name == "" {
		name = pid
	}
	pos := strings.TrimSpace(fallbackPos)
	isDef := 0
	if strings.EqualFold(pos, "DEF") {
		isDef = 1
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO players (player_id, full_name, position, nfl_team, active, is_defense)
		VALUES (?, ?, ?, ?, 0, ?)
		ON CONFLICT(player_id) DO NOTHING
	`, pid, name, nullIfEmpty(pos), nullIfEmpty(fallbackTeam), isDef); err != nil {
		return fmt.Errorf("insert stub player %s: %w", pid, err)
	}

	idx.set(pid, mergePositions(pos, nil))
	return nil
}

func mergePositions(primary string, fantasy []string) []string {
	seen := make(map[string]struct{}, len(fantasy)+1)
	out := make([]string, 0, len(fantasy)+1)
	add := func(p string) {
		p = strings.ToUpper(strings.TrimSpace(p))
		if p == "" {
			return
		}
		if _, ok := seen[p]; !ok {
			seen[p] = struct{}{}
			out = append(out, p)
		}
	}
	for _, p := range fantasy {
		add(p)
	}
	add(primary)
	return out
}
