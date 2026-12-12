package analytics

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"unicode"
)

type leagueRef struct {
	LeagueID         string
	Season           int
	Name             string
	Status           string
	IsSupplemental   bool
	TotalRosters     int
	PlayoffTeams     *int
	PlayoffWeekStart *int
	MaxKeepers       *int
	WaiverBudget     *int
	TradeDeadline    *int
}

// resolveLeague resolves a single league by explicit LeagueID or Season (respecting IncludeSupplemental).
// If both LeagueID and Season are empty/zero, it resolves the latest season matching IncludeSupplemental.
func (r *Repository) resolveLeague(ctx context.Context, season int, leagueID string, includeSupplemental bool) (*leagueRef, error) {
	leagueID = strings.TrimSpace(leagueID)
	suppFlag := supplementalFilterInt(includeSupplemental)

	var (
		row *sql.Row
	)
	switch {
	case leagueID != "":
		row = r.db.QueryRowContext(ctx, `
			SELECT league_id, season, name, status, is_supplemental, total_rosters,
			       playoff_teams, playoff_week_start, max_keepers, waiver_budget, trade_deadline
			FROM leagues
			WHERE league_id = ?
			  AND (? = 1 OR is_supplemental = 0)
		`, leagueID, suppFlag)
	case season > 0:
		row = r.db.QueryRowContext(ctx, `
			SELECT league_id, season, name, status, is_supplemental, total_rosters,
			       playoff_teams, playoff_week_start, max_keepers, waiver_budget, trade_deadline
			FROM leagues
			WHERE season = ?
			  AND (? = 1 OR is_supplemental = 0)
			ORDER BY is_supplemental ASC, league_id ASC
			LIMIT 1
		`, season, suppFlag)
	default:
		row = r.db.QueryRowContext(ctx, `
			SELECT league_id, season, name, status, is_supplemental, total_rosters,
			       playoff_teams, playoff_week_start, max_keepers, waiver_budget, trade_deadline
			FROM leagues
			WHERE (? = 1 OR is_supplemental = 0)
			ORDER BY season DESC, is_supplemental ASC, league_id ASC
			LIMIT 1
		`, suppFlag)
	}

	var (
		ref                            leagueRef
		isSupp                         int
		playoffTeams, playoffWeekStart sql.NullInt64
		maxKeepers, waiverBudget       sql.NullInt64
		tradeDeadline                  sql.NullInt64
	)
	err := row.Scan(
		&ref.LeagueID, &ref.Season, &ref.Name, &ref.Status, &isSupp, &ref.TotalRosters,
		&playoffTeams, &playoffWeekStart, &maxKeepers, &waiverBudget, &tradeDeadline,
	)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("%w: league not found (season=%d, league_id=%q, include_supplemental=%v)", ErrNotFound, season, leagueID, includeSupplemental)
	}
	if err != nil {
		return nil, fmt.Errorf("resolve league: %w", err)
	}
	ref.IsSupplemental = isSupp == 1
	ref.PlayoffTeams = nullIntPtr(playoffTeams)
	ref.PlayoffWeekStart = nullIntPtr(playoffWeekStart)
	ref.MaxKeepers = nullIntPtr(maxKeepers)
	ref.WaiverBudget = nullIntPtr(waiverBudget)
	ref.TradeDeadline = nullIntPtr(tradeDeadline)
	return &ref, nil
}

// ResolveManager resolves a manager query (manager_id, sleeper_user_id, canonical_name,
// display_name, username, or team_name) using tiered exact, prefix, substring, and fuzzy matching.
func (r *Repository) ResolveManager(ctx context.Context, query string) (*ManagerInfo, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, fmt.Errorf("%w: manager query is required", ErrInvalidInput)
	}

	type managerCandidate struct {
		info      ManagerInfo
		names     []string // canonical_name, display_name, username
		teamNames []string
		ids       []string // manager_id, sleeper_user_id
	}

	byID := make(map[string]*managerCandidate)

	mRows, err := r.db.QueryContext(ctx, `SELECT manager_id, canonical_name FROM managers ORDER BY manager_id ASC`)
	if err != nil {
		return nil, fmt.Errorf("query managers: %w", err)
	}
	for mRows.Next() {
		var id, name string
		if err := mRows.Scan(&id, &name); err != nil {
			mRows.Close()
			return nil, err
		}
		byID[id] = &managerCandidate{
			info:  ManagerInfo{ManagerID: id, CanonicalName: name},
			names: []string{name},
			ids:   []string{id},
		}
	}
	if err := mRows.Err(); err != nil {
		mRows.Close()
		return nil, err
	}
	mRows.Close()

	aRows, err := r.db.QueryContext(ctx, `
		SELECT manager_id, sleeper_user_id, display_name, COALESCE(username, '')
		FROM manager_sleeper_aliases
		ORDER BY sleeper_user_id ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("query manager aliases: %w", err)
	}
	for aRows.Next() {
		var mgrID, uid, disp, uname string
		if err := aRows.Scan(&mgrID, &uid, &disp, &uname); err != nil {
			aRows.Close()
			return nil, err
		}
		c, ok := byID[mgrID]
		if !ok {
			continue
		}
		c.info.Aliases = append(c.info.Aliases, ManagerAlias{
			SleeperUserID: uid,
			DisplayName:   disp,
			Username:      uname,
		})
		c.ids = append(c.ids, uid)
		if disp != "" {
			c.names = append(c.names, disp)
		}
		if uname != "" {
			c.names = append(c.names, uname)
		}
	}
	if err := aRows.Err(); err != nil {
		aRows.Close()
		return nil, err
	}
	aRows.Close()

	tRows, err := r.db.QueryContext(ctx, `
		SELECT DISTINCT manager_id, team_name
		FROM season_teams
		WHERE manager_id IS NOT NULL AND team_name IS NOT NULL AND TRIM(team_name) != ''
	`)
	if err != nil {
		return nil, fmt.Errorf("query team names: %w", err)
	}
	for tRows.Next() {
		var mgrID, teamName string
		if err := tRows.Scan(&mgrID, &teamName); err != nil {
			tRows.Close()
			return nil, err
		}
		if c, ok := byID[mgrID]; ok {
			c.teamNames = append(c.teamNames, teamName)
		}
	}
	if err := tRows.Err(); err != nil {
		tRows.Close()
		return nil, err
	}
	tRows.Close()

	qLower := strings.ToLower(q)
	qNorm := normalizeToken(q)

	type scoredMatch struct {
		cand  *managerCandidate
		tier  int // lower is better: 0=exact ID, 1=exact name/alias, 2=exact norm name, 3=exact team name, 4=prefix name, 5=substring name, 6=substring team, 7=fuzzy edit distance
		score int // secondary tie-breaker (lower is better, e.g. edit distance or length diff)
	}

	var matches []scoredMatch
	for _, c := range byID {
		bestTier := 999
		bestScore := 999

		consider := func(tier, score int) {
			if tier < bestTier || (tier == bestTier && score < bestScore) {
				bestTier = tier
				bestScore = score
			}
		}

		for _, id := range c.ids {
			if strings.EqualFold(id, q) {
				consider(0, 0)
			}
		}
		for _, n := range c.names {
			nLower := strings.ToLower(strings.TrimSpace(n))
			nNorm := normalizeToken(n)
			if nLower == qLower {
				consider(1, 0)
			} else if qNorm != "" && nNorm == qNorm {
				consider(2, 0)
			} else if strings.HasPrefix(nLower, qLower) || (qNorm != "" && strings.HasPrefix(nNorm, qNorm)) {
				consider(4, absInt(len(nNorm)-len(qNorm)))
			} else if strings.Contains(nLower, qLower) || (qNorm != "" && strings.Contains(nNorm, qNorm)) {
				consider(5, absInt(len(nNorm)-len(qNorm)))
			} else if qNorm != "" && nNorm != "" {
				d := levenshtein(qNorm, nNorm)
				maxDist := maxFuzzyDistance(len(qNorm), len(nNorm))
				if d <= maxDist {
					consider(7, d)
				}
			}
		}
		for _, tn := range c.teamNames {
			tLower := strings.ToLower(strings.TrimSpace(tn))
			tNorm := normalizeToken(tn)
			if tLower == qLower || (qNorm != "" && tNorm == qNorm) {
				consider(3, 0)
			} else if strings.Contains(tLower, qLower) || (qNorm != "" && strings.Contains(tNorm, qNorm)) {
				consider(6, absInt(len(tNorm)-len(qNorm)))
			}
		}

		if bestTier < 999 {
			matches = append(matches, scoredMatch{cand: c, tier: bestTier, score: bestScore})
		}
	}

	if len(matches) == 0 {
		return nil, fmt.Errorf("%w: manager %q", ErrNotFound, query)
	}

	sort.Slice(matches, func(i, j int) bool {
		if matches[i].tier != matches[j].tier {
			return matches[i].tier < matches[j].tier
		}
		if matches[i].score != matches[j].score {
			return matches[i].score < matches[j].score
		}
		return matches[i].cand.info.CanonicalName < matches[j].cand.info.CanonicalName
	})

	best := matches[0]
	var tied []string
	for _, m := range matches {
		if m.tier == best.tier && m.score == best.score {
			tied = append(tied, m.cand.info.CanonicalName)
		}
	}
	if len(tied) > 1 {
		return nil, fmt.Errorf("%w: %q matched %s", ErrAmbiguousManager, query, strings.Join(tied, ", "))
	}

	res := best.cand.info
	return &res, nil
}

// ResolvePlayer resolves a player by exact player_id or name matching (exact, prefix, substring, or fuzzy).
// Players who actually have league activity (drafted, rostered, or transacted) are prioritized on ties.
func (r *Repository) ResolvePlayer(ctx context.Context, query string) (*PlayerInfo, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, fmt.Errorf("%w: player query is required", ErrInvalidInput)
	}

	// 1. Direct exact player_id match.
	if p, ok, err := r.getPlayerByID(ctx, q); err != nil {
		return nil, err
	} else if ok {
		return p, nil
	}

	// 2. Exact case-insensitive full_name or search_full_name match.
	qLower := strings.ToLower(q)
	qNorm := normalizeToken(q)

	rows, err := r.db.QueryContext(ctx, `
		SELECT
			p.player_id,
			p.full_name,
			COALESCE(p.position, ''),
			COALESCE(p.nfl_team, ''),
			COALESCE(p.status, ''),
			COALESCE(p.injury_status, ''),
			p.age,
			p.years_exp,
			COALESCE(p.search_rank, 9999999) AS search_rank,
			(
				CASE WHEN EXISTS (SELECT 1 FROM team_week_players twp WHERE twp.player_id = p.player_id) THEN 1 ELSE 0 END +
				CASE WHEN EXISTS (SELECT 1 FROM draft_picks dp WHERE dp.player_id = p.player_id) THEN 1 ELSE 0 END +
				CASE WHEN EXISTS (SELECT 1 FROM transaction_assets ta WHERE ta.player_id = p.player_id) THEN 1 ELSE 0 END
			) AS league_relevance
		FROM players p
		WHERE LOWER(p.full_name) LIKE ?
		   OR LOWER(COALESCE(p.search_full_name, '')) LIKE ?
		ORDER BY league_relevance DESC, search_rank ASC, p.full_name ASC
		LIMIT 50
	`, "%"+qLower+"%", "%"+qNorm+"%")
	if err != nil {
		return nil, fmt.Errorf("search players: %w", err)
	}
	defer rows.Close()

	type playerCand struct {
		info       PlayerInfo
		searchRank int
		relevance  int
		tier       int
		score      int
	}

	var cands []playerCand
	for rows.Next() {
		var (
			c        playerCand
			age      sql.NullInt64
			yearsExp sql.NullInt64
		)
		if err := rows.Scan(
			&c.info.PlayerID, &c.info.FullName, &c.info.Position, &c.info.NFLTeam,
			&c.info.Status, &c.info.InjuryStatus, &age, &yearsExp,
			&c.searchRank, &c.relevance,
		); err != nil {
			return nil, err
		}
		c.info.Age = nullIntPtr(age)
		c.info.YearsExp = nullIntPtr(yearsExp)

		nameLower := strings.ToLower(c.info.FullName)
		nameNorm := normalizeToken(c.info.FullName)
		switch {
		case nameLower == qLower:
			c.tier = 0
			c.score = 0
		case qNorm != "" && nameNorm == qNorm:
			c.tier = 1
			c.score = 0
		case strings.HasPrefix(nameLower, qLower):
			c.tier = 2
			c.score = absInt(len(nameLower) - len(qLower))
		default:
			c.tier = 3
			c.score = absInt(len(nameLower) - len(qLower))
		}
		cands = append(cands, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if len(cands) > 0 {
		sort.Slice(cands, func(i, j int) bool {
			if cands[i].tier != cands[j].tier {
				return cands[i].tier < cands[j].tier
			}
			// Prefer players who have actually appeared in this league.
			if (cands[i].relevance > 0) != (cands[j].relevance > 0) {
				return cands[i].relevance > cands[j].relevance
			}
			if cands[i].relevance != cands[j].relevance {
				return cands[i].relevance > cands[j].relevance
			}
			if cands[i].score != cands[j].score {
				return cands[i].score < cands[j].score
			}
			if cands[i].searchRank != cands[j].searchRank {
				return cands[i].searchRank < cands[j].searchRank
			}
			return cands[i].info.PlayerID < cands[j].info.PlayerID
		})
		res := cands[0].info
		return &res, nil
	}

	// 3. Fallback fuzzy match over league-active players (handles minor typos like "Patrick Mahones").
	activeRows, err := r.db.QueryContext(ctx, `
		SELECT DISTINCT
			p.player_id, p.full_name, COALESCE(p.position, ''), COALESCE(p.nfl_team, ''),
			COALESCE(p.status, ''), COALESCE(p.injury_status, ''), p.age, p.years_exp
		FROM players p
		WHERE EXISTS (SELECT 1 FROM team_week_players twp WHERE twp.player_id = p.player_id)
		   OR EXISTS (SELECT 1 FROM draft_picks dp WHERE dp.player_id = p.player_id)
		   OR EXISTS (SELECT 1 FROM transaction_assets ta WHERE ta.player_id = p.player_id)
	`)
	if err != nil {
		return nil, fmt.Errorf("fuzzy search players: %w", err)
	}
	defer activeRows.Close()

	bestDist := 999
	var bestPlayer *PlayerInfo
	for activeRows.Next() {
		var (
			p        PlayerInfo
			age      sql.NullInt64
			yearsExp sql.NullInt64
		)
		if err := activeRows.Scan(
			&p.PlayerID, &p.FullName, &p.Position, &p.NFLTeam,
			&p.Status, &p.InjuryStatus, &age, &yearsExp,
		); err != nil {
			return nil, err
		}
		p.Age = nullIntPtr(age)
		p.YearsExp = nullIntPtr(yearsExp)

		nameNorm := normalizeToken(p.FullName)
		if nameNorm == "" || qNorm == "" {
			continue
		}
		d := levenshtein(qNorm, nameNorm)
		if d <= maxFuzzyDistance(len(qNorm), len(nameNorm)) && d < bestDist {
			bestDist = d
			pCopy := p
			bestPlayer = &pCopy
		}
	}
	if err := activeRows.Err(); err != nil {
		return nil, err
	}
	if bestPlayer != nil {
		return bestPlayer, nil
	}

	return nil, fmt.Errorf("%w: player %q", ErrNotFound, query)
}

func (r *Repository) getPlayerByID(ctx context.Context, playerID string) (*PlayerInfo, bool, error) {
	var (
		p        PlayerInfo
		age      sql.NullInt64
		yearsExp sql.NullInt64
	)
	err := r.db.QueryRowContext(ctx, `
		SELECT
			player_id, full_name, COALESCE(position, ''), COALESCE(nfl_team, ''),
			COALESCE(status, ''), COALESCE(injury_status, ''), age, years_exp
		FROM players
		WHERE player_id = ?
	`, playerID).Scan(
		&p.PlayerID, &p.FullName, &p.Position, &p.NFLTeam,
		&p.Status, &p.InjuryStatus, &age, &yearsExp,
	)
	if err == sql.ErrNoRows {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("lookup player %q: %w", playerID, err)
	}
	p.Age = nullIntPtr(age)
	p.YearsExp = nullIntPtr(yearsExp)
	return &p, true, nil
}

func normalizeToken(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func maxFuzzyDistance(lenA, lenB int) int {
	m := lenA
	if lenB < m {
		m = lenB
	}
	switch {
	case m <= 3:
		return 0
	case m <= 6:
		return 1
	case m <= 10:
		return 2
	default:
		return 3
	}
}

func levenshtein(a, b string) int {
	ra := []rune(a)
	rb := []rune(b)
	la, lb := len(ra), len(rb)
	if la == 0 {
		return lb
	}
	if lb == 0 {
		return la
	}

	prev := make([]int, lb+1)
	curr := make([]int, lb+1)
	for j := 0; j <= lb; j++ {
		prev[j] = j
	}
	for i := 1; i <= la; i++ {
		curr[0] = i
		for j := 1; j <= lb; j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			del := prev[j] + 1
			ins := curr[j-1] + 1
			sub := prev[j-1] + cost
			m := del
			if ins < m {
				m = ins
			}
			if sub < m {
				m = sub
			}
			curr[j] = m
		}
		prev, curr = curr, prev
	}
	return prev[lb]
}

func absInt(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func nullIntPtr(v sql.NullInt64) *int {
	if !v.Valid {
		return nil
	}
	n := int(v.Int64)
	return &n
}

func nullInt64Ptr(v sql.NullInt64) *int64 {
	if !v.Valid {
		return nil
	}
	n := v.Int64
	return &n
}

func nullFloatPtr(v sql.NullFloat64) *float64 {
	if !v.Valid {
		return nil
	}
	f := v.Float64
	return &f
}

func nullStringPtr(v sql.NullString) *string {
	if !v.Valid || strings.TrimSpace(v.String) == "" {
		return nil
	}
	s := v.String
	return &s
}

func nullBoolPtr(v sql.NullInt64) *bool {
	if !v.Valid {
		return nil
	}
	b := v.Int64 != 0
	return &b
}
