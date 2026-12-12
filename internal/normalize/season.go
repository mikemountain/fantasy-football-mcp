package normalize

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

type leagueMeta struct {
	raw            rawLeague
	settings       rawLeagueSettings
	seasonInt      int
	isSupplemental bool
}

type seasonStats struct {
	seasonTeams       int
	bracketMatches    int
	matchups          int
	teamWeeks         int
	teamWeekPlayers   int
	drafts            int
	draftPicks        int
	transactions      int
	transactionAssets int
	tradedPicks       int
}

type starterSlot struct {
	slotIndex int
	slotType  string
}

func (n *Normalizer) normalizeSeason(ctx context.Context, lm leagueMeta, players *playerIndex) (seasonStats, error) {
	var stats seasonStats
	leagueID := lm.raw.LeagueID

	// Preload all raw payloads for this league before opening the write transaction
	// so read queries stay cleanly separated from the write transaction.
	usersRaw, _, err := n.loadRawPayload(ctx, fmt.Sprintf("/league/%s/users", leagueID))
	if err != nil {
		return stats, fmt.Errorf("load users for %s: %w", leagueID, err)
	}
	rostersRaw, _, err := n.loadRawPayload(ctx, fmt.Sprintf("/league/%s/rosters", leagueID))
	if err != nil {
		return stats, fmt.Errorf("load rosters for %s: %w", leagueID, err)
	}
	winnersRaw, _, err := n.loadRawPayload(ctx, fmt.Sprintf("/league/%s/winners_bracket", leagueID))
	if err != nil {
		return stats, fmt.Errorf("load winners_bracket for %s: %w", leagueID, err)
	}
	losersRaw, _, err := n.loadRawPayload(ctx, fmt.Sprintf("/league/%s/losers_bracket", leagueID))
	if err != nil {
		return stats, fmt.Errorf("load losers_bracket for %s: %w", leagueID, err)
	}
	draftsRaw, _, err := n.loadRawPayload(ctx, fmt.Sprintf("/league/%s/drafts", leagueID))
	if err != nil {
		return stats, fmt.Errorf("load drafts for %s: %w", leagueID, err)
	}
	tradedPicksRaw, _, err := n.loadRawPayload(ctx, fmt.Sprintf("/league/%s/traded_picks", leagueID))
	if err != nil {
		return stats, fmt.Errorf("load traded_picks for %s: %w", leagueID, err)
	}
	matchupPayloads, err := n.loadNumberedEndpoints(ctx, fmt.Sprintf("/league/%s/matchups/", leagueID))
	if err != nil {
		return stats, fmt.Errorf("load matchups for %s: %w", leagueID, err)
	}
	txPayloads, err := n.loadNumberedEndpoints(ctx, fmt.Sprintf("/league/%s/transactions/", leagueID))
	if err != nil {
		return stats, fmt.Errorf("load transactions for %s: %w", leagueID, err)
	}

	// Parse draft list and preload /draft/{id} and /draft/{id}/picks payloads.
	var draftSummaries []rawDraft
	if !isNullOrEmptyJSON(draftsRaw) {
		if err := json.Unmarshal(draftsRaw, &draftSummaries); err != nil {
			return stats, fmt.Errorf("unmarshal drafts for %s: %w", leagueID, err)
		}
	}
	type loadedDraft struct {
		detail rawDraft
		picks  []rawDraftPick
	}
	seenDrafts := make(map[string]struct{}, len(draftSummaries))
	loadedDrafts := make([]loadedDraft, 0, len(draftSummaries))
	for _, ds := range draftSummaries {
		did := strings.TrimSpace(ds.DraftID)
		if did == "" {
			continue
		}
		if _, dup := seenDrafts[did]; dup {
			continue
		}
		seenDrafts[did] = struct{}{}

		detail := ds
		if dRaw, ok, err := n.loadRawPayload(ctx, fmt.Sprintf("/draft/%s", did)); err != nil {
			return stats, fmt.Errorf("load /draft/%s: %w", did, err)
		} else if ok && !isNullOrEmptyJSON(dRaw) {
			if err := json.Unmarshal(dRaw, &detail); err != nil {
				return stats, fmt.Errorf("unmarshal /draft/%s: %w", did, err)
			}
		}
		detail.DraftID = did
		if strings.TrimSpace(detail.LeagueID) == "" {
			detail.LeagueID = leagueID
		}

		var picks []rawDraftPick
		if pRaw, ok, err := n.loadRawPayload(ctx, fmt.Sprintf("/draft/%s/picks", did)); err != nil {
			return stats, fmt.Errorf("load /draft/%s/picks: %w", did, err)
		} else if ok && !isNullOrEmptyJSON(pRaw) {
			if err := json.Unmarshal(pRaw, &picks); err != nil {
				return stats, fmt.Errorf("unmarshal /draft/%s/picks: %w", did, err)
			}
		}

		loadedDrafts = append(loadedDrafts, loadedDraft{detail: detail, picks: picks})
	}
	sort.Slice(loadedDrafts, func(i, j int) bool {
		return loadedDrafts[i].detail.DraftID < loadedDrafts[j].detail.DraftID
	})

	// Parse users, rosters, brackets.
	var users []rawUser
	if !isNullOrEmptyJSON(usersRaw) {
		if err := json.Unmarshal(usersRaw, &users); err != nil {
			return stats, fmt.Errorf("unmarshal users for %s: %w", leagueID, err)
		}
	}
	userByID := make(map[string]rawUser, len(users))
	for _, u := range users {
		uid := strings.TrimSpace(u.UserID)
		if uid != "" {
			u.UserID = uid
			userByID[uid] = u
		}
	}

	var rosters []rawRoster
	if !isNullOrEmptyJSON(rostersRaw) {
		if err := json.Unmarshal(rostersRaw, &rosters); err != nil {
			return stats, fmt.Errorf("unmarshal rosters for %s: %w", leagueID, err)
		}
	}
	sort.Slice(rosters, func(i, j int) bool {
		return rosters[i].RosterID < rosters[j].RosterID
	})

	playoffWeekStart := derefInt(lm.settings.PlayoffWeekStart)
	finalLeg := derefInt(lm.settings.Leg)
	playoffTeams := derefInt(lm.settings.PlayoffTeams)
	playoffType := derefInt(lm.settings.PlayoffType)

	brackets, err := parseBracketRecords(winnersRaw, losersRaw, playoffWeekStart)
	if err != nil {
		return stats, fmt.Errorf("parse brackets for %s: %w", leagueID, err)
	}

	// Derive standings before inserting season_teams.
	standingInputs := make([]TeamStandingInput, 0, len(rosters))
	for _, r := range rosters {
		standingInputs = append(standingInputs, TeamStandingInput{
			RosterID:    r.RosterID,
			Wins:        r.Settings.Wins,
			Losses:      r.Settings.Losses,
			Ties:        r.Settings.Ties,
			Fpts:        CombineSplitPoints(r.Settings.Fpts, r.Settings.FptsDecimal),
			FptsAgainst: CombineSplitPoints(r.Settings.FptsAgainst, r.Settings.FptsAgainstDecimal),
		})
	}
	standings := DeriveSeasonStandings(StandingsLeagueInfo{
		Status:           lm.raw.Status,
		TotalRosters:     lm.raw.TotalRosters,
		PlayoffTeams:     playoffTeams,
		PlayoffType:      playoffType,
		PlayoffWeekStart: playoffWeekStart,
		FinalLeg:         finalLeg,
	}, standingInputs, brackets)

	// Begin atomic per-season transaction.
	tx, err := n.db.BeginTx(ctx, nil)
	if err != nil {
		return stats, fmt.Errorf("begin tx for league %s: %w", leagueID, err)
	}
	defer tx.Rollback()

	// 1. Delete existing Silver rows for this league in strict leaf-to-root order for 100% idempotency.
	if err := clearLeagueInTx(ctx, tx, leagueID); err != nil {
		return stats, err
	}

	// 2. Insert league, divisions, roster slots, scoring rules.
	// Adjust effective start_week if played matchups exist earlier than settings.start_week
	// (e.g., Sleeper 2019/2020 leagues report settings.start_week=3 despite playing weeks 1-2).
	if earliest := earliestPlayedMatchupWeek(matchupPayloads); earliest > 0 {
		if lm.settings.StartWeek <= 0 || earliest < lm.settings.StartWeek {
			lm.settings.StartWeek = earliest
		}
	}
	if err := insertLeagueAndRulesInTx(ctx, tx, lm); err != nil {
		return stats, err
	}

	// Build starter slots metadata in exact array order.
	starterSlots := make([]starterSlot, 0, len(lm.raw.RosterPositions))
	starterSlotTypes := make([]string, 0, len(lm.raw.RosterPositions))
	for idx, rawSlot := range lm.raw.RosterPositions {
		st := strings.TrimSpace(rawSlot)
		if !strings.EqualFold(st, "BN") && st != "" {
			starterSlots = append(starterSlots, starterSlot{slotIndex: idx, slotType: st})
			starterSlotTypes = append(starterSlotTypes, st)
		}
	}

	// 3. Insert season_teams & season_team_co_owners.
	rosterManager := make(map[int]string, len(rosters))
	rosterOwner := make(map[int]string, len(rosters))
	validRosters := make(map[int]bool, len(rosters))

	for _, r := range rosters {
		validRosters[r.RosterID] = true

		ownerID := strings.TrimSpace(r.OwnerID)
		var managerID string
		if ownerID != "" {
			managerID = n.cfg.CanonicalManagerID(ownerID)
			if err := n.ensureUserInTx(ctx, tx, ownerID, userByID[ownerID]); err != nil {
				return stats, err
			}
			rosterOwner[r.RosterID] = ownerID
			rosterManager[r.RosterID] = managerID
		}

		var teamName string
		isComm := 0
		if u, ok := userByID[ownerID]; ok {
			teamName = strings.TrimSpace(u.Metadata["team_name"])
			if u.IsOwner != nil && *u.IsOwner {
				isComm = 1
			}
		}

		fpts := CombineSplitPoints(r.Settings.Fpts, r.Settings.FptsDecimal)
		fptsAgainst := CombineSplitPoints(r.Settings.FptsAgainst, r.Settings.FptsAgainstDecimal)
		ppts := CombineSplitPoints(r.Settings.Ppts, r.Settings.PptsDecimal)

		st := standings[r.RosterID]

		if _, err := tx.ExecContext(ctx, `
			INSERT INTO season_teams (
				league_id, roster_id, owner_user_id, manager_id, division_id,
				team_name, is_commissioner, wins, losses, ties,
				fpts, fpts_against, ppts, waiver_budget_used,
				regular_season_rank, final_standing, made_playoffs, is_champion,
				record_string, streak
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`,
			leagueID,
			r.RosterID,
			nullIfEmpty(ownerID),
			nullIfEmpty(managerID),
			nullIfZeroInt(r.Settings.Division),
			nullIfEmpty(teamName),
			isComm,
			r.Settings.Wins,
			r.Settings.Losses,
			r.Settings.Ties,
			fpts,
			fptsAgainst,
			ppts,
			r.Settings.WaiverBudgetUsed,
			st.RegularSeasonRank,
			st.FinalStanding,
			st.MadePlayoffs,
			st.IsChampion,
			nullIfEmpty(r.Metadata["record"]),
			nullIfEmpty(r.Metadata["streak"]),
		); err != nil {
			return stats, fmt.Errorf("insert season_team (%s, %d): %w", leagueID, r.RosterID, err)
		}
		stats.seasonTeams++

		seenCo := make(map[string]struct{}, len(r.CoOwners))
		for _, coID := range r.CoOwners {
			coID = strings.TrimSpace(coID)
			if coID == "" {
				continue
			}
			if _, dup := seenCo[coID]; dup {
				continue
			}
			seenCo[coID] = struct{}{}
			coMgr := n.cfg.CanonicalManagerID(coID)
			if err := n.ensureUserInTx(ctx, tx, coID, userByID[coID]); err != nil {
				return stats, err
			}
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO season_team_co_owners (league_id, roster_id, sleeper_user_id, manager_id)
				VALUES (?, ?, ?, ?)
			`, leagueID, r.RosterID, coID, coMgr); err != nil {
				return stats, fmt.Errorf("insert co_owner (%s, %d, %s): %w", leagueID, r.RosterID, coID, err)
			}
		}
	}

	// 4. Insert bracket_matches & build bracket lookup index for playoff matchups.
	type bracketKey struct {
		week int
		rMin int
		rMax int
	}
	bracketLookup := make(map[bracketKey]BracketMatchRecord, len(brackets))

	for _, bm := range brackets {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO bracket_matches (
				league_id, bracket_type, match_num, round, week,
				t1_roster_id, t2_roster_id, winner_roster_id, loser_roster_id,
				placement_rank, t1_from_match, t1_from_outcome,
				t2_from_match, t2_from_outcome,
				t1_original_roster_id, t2_original_roster_id
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`,
			leagueID,
			bm.BracketType,
			bm.MatchNum,
			bm.Round,
			bm.Week,
			validRosterPtr(bm.T1RosterID, validRosters),
			validRosterPtr(bm.T2RosterID, validRosters),
			validRosterPtr(bm.WinnerRosterID, validRosters),
			validRosterPtr(bm.LoserRosterID, validRosters),
			bm.PlacementRank,
			bm.T1FromMatch,
			bm.T1FromOutcome,
			bm.T2FromMatch,
			bm.T2FromOutcome,
			validRosterPtr(bm.T1OriginalRoster, validRosters),
			validRosterPtr(bm.T2OriginalRoster, validRosters),
		); err != nil {
			return stats, fmt.Errorf("insert bracket_match (%s, %s, %d): %w", leagueID, bm.BracketType, bm.MatchNum, err)
		}
		stats.bracketMatches++

		if bm.Week != nil && bm.T1RosterID != nil && bm.T2RosterID != nil {
			r1, r2 := *bm.T1RosterID, *bm.T2RosterID
			if r1 > r2 {
				r1, r2 = r2, r1
			}
			bracketLookup[bracketKey{week: *bm.Week, rMin: r1, rMax: r2}] = bm
		}
	}

	// 5. Insert matchups, team_weeks, and team_week_players.
	for _, wp := range matchupPayloads {
		if isNullOrEmptyJSON(wp.payload) {
			continue
		}
		var rows []rawMatchup
		if err := json.Unmarshal(wp.payload, &rows); err != nil {
			return stats, fmt.Errorf("unmarshal matchups (%s, week %d): %w", leagueID, wp.num, err)
		}
		if len(rows) == 0 {
			continue
		}

		week := wp.num
		isPendingWeek := lm.raw.Status != "complete" && finalLeg > 0 && week >= finalLeg

		// Group non-null matchup_ids.
		byMatchupID := make(map[int][]rawMatchup)
		for _, m := range rows {
			if m.MatchupID != nil {
				byMatchupID[*m.MatchupID] = append(byMatchupID[*m.MatchupID], m)
			}
		}

		matchupIDs := make([]int, 0, len(byMatchupID))
		for mid := range byMatchupID {
			matchupIDs = append(matchupIDs, mid)
		}
		sort.Ints(matchupIDs)

		type teamGameInfo struct {
			matchupID  int
			gameType   string
			oppRoster  *int
			oppManager string
			oppPoints  *float64
			result     string
		}
		teamGameByRoster := make(map[int]teamGameInfo, len(rows))

		for _, mid := range matchupIDs {
			group := byMatchupID[mid]
			sort.Slice(group, func(i, j int) bool {
				return group[i].RosterID < group[j].RosterID
			})

			m1 := group[0]
			eff1 := effectivePoints(m1.Points, m1.CustomPoints)
			mgr1 := rosterManager[m1.RosterID]

			var (
				m2             *rawMatchup
				eff2           float64
				mgr2           string
				team2RosterArg any
				team2MgrArg    any
				team2PtsArg    any
			)
			if len(group) >= 2 {
				m2 = &group[1]
				eff2 = effectivePoints(m2.Points, m2.CustomPoints)
				mgr2 = rosterManager[m2.RosterID]
				team2RosterArg = m2.RosterID
				team2MgrArg = nullIfEmpty(mgr2)
				team2PtsArg = eff2
			}

			gameType := "regular"
			var (
				bracketTypeArg     any
				bracketRoundArg    any
				bracketMatchNumArg any
				placementRankArg   any
				matchedBM          *BracketMatchRecord
			)
			if playoffWeekStart > 0 && week >= playoffWeekStart {
				if m2 != nil {
					rMin, rMax := m1.RosterID, m2.RosterID
					if rMin > rMax {
						rMin, rMax = rMax, rMin
					}
					if bm, ok := bracketLookup[bracketKey{week: week, rMin: rMin, rMax: rMax}]; ok {
						bmCopy := bm
						matchedBM = &bmCopy
						if bm.BracketType == "winners" {
							gameType = "winners_bracket"
						} else {
							gameType = "losers_bracket"
						}
						bracketTypeArg = bm.BracketType
						bracketRoundArg = bm.Round
						bracketMatchNumArg = bm.MatchNum
						placementRankArg = bm.PlacementRank
					} else {
						gameType = "consolation"
					}
				} else {
					gameType = "consolation"
				}
			}

			isPending := isPendingWeek
			if matchedBM != nil && lm.raw.Status != "complete" && matchedBM.WinnerRosterID == nil {
				isPending = true
			}
			if m2 != nil && lm.raw.Status != "complete" && eff1 == 0 && eff2 == 0 {
				isPending = true
			}

			var (
				winnerArg any
				loserArg  any
				isTie     int
				marginArg any
				res1      = "PENDING"
				res2      = "PENDING"
			)
			if m2 != nil {
				margin := roundTo(math.Abs(eff1-eff2), 2)
				marginArg = margin
				if !isPending {
					switch {
					case eff1 > eff2:
						winnerArg = m1.RosterID
						loserArg = m2.RosterID
						res1, res2 = "W", "L"
					case eff2 > eff1:
						winnerArg = m2.RosterID
						loserArg = m1.RosterID
						res1, res2 = "L", "W"
					default:
						isTie = 1
						res1, res2 = "T", "T"
					}
				}
			}

			if _, err := tx.ExecContext(ctx, `
				INSERT INTO matchups (
					league_id, week, matchup_id, game_type,
					bracket_type, bracket_round, bracket_match_num, placement_rank,
					team1_roster_id, team1_manager_id, team1_points,
					team2_roster_id, team2_manager_id, team2_points,
					winner_roster_id, loser_roster_id, is_tie, margin
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			`,
				leagueID, week, mid, gameType,
				bracketTypeArg, bracketRoundArg, bracketMatchNumArg, placementRankArg,
				m1.RosterID, nullIfEmpty(mgr1), eff1,
				team2RosterArg, team2MgrArg, team2PtsArg,
				winnerArg, loserArg, isTie, marginArg,
			); err != nil {
				return stats, fmt.Errorf("insert matchup (%s, w=%d, mid=%d): %w", leagueID, week, mid, err)
			}
			stats.matchups++

			if m2 != nil {
				r2ID := m2.RosterID
				r1ID := m1.RosterID
				p2 := eff2
				p1 := eff1
				teamGameByRoster[m1.RosterID] = teamGameInfo{
					matchupID:  mid,
					gameType:   gameType,
					oppRoster:  &r2ID,
					oppManager: mgr2,
					oppPoints:  &p2,
					result:     res1,
				}
				teamGameByRoster[m2.RosterID] = teamGameInfo{
					matchupID:  mid,
					gameType:   gameType,
					oppRoster:  &r1ID,
					oppManager: mgr1,
					oppPoints:  &p1,
					result:     res2,
				}
			} else {
				teamGameByRoster[m1.RosterID] = teamGameInfo{
					matchupID: mid,
					gameType:  gameType,
					result:    "PENDING",
				}
			}
		}

		// Insert team_weeks and team_week_players for every roster in the week (including byes).
		sort.Slice(rows, func(i, j int) bool {
			return rows[i].RosterID < rows[j].RosterID
		})

		for _, m := range rows {
			if !validRosters[m.RosterID] {
				continue
			}

			effPts := effectivePoints(m.Points, m.CustomPoints)
			mgrID := rosterManager[m.RosterID]

			// Build starter slot alignment (skipping empty "0" slots).
			type playerRow struct {
				playerID         string
				points           float64
				isStarter        int
				starterSlotIndex *int
				starterSlotType  *string
			}
			playerMap := make(map[string]playerRow, len(m.Players)+len(m.Starters))

			for i, rawPID := range m.Starters {
				pid := strings.TrimSpace(rawPID)
				if pid == "" || pid == "0" {
					continue
				}
				pts, ok := m.PlayersPoints[pid]
				if !ok && i < len(m.StartersPoints) {
					pts = m.StartersPoints[i]
				}
				var slotIdx *int
				var slotType *string
				if i < len(starterSlots) {
					si := starterSlots[i].slotIndex
					st := starterSlots[i].slotType
					slotIdx = &si
					slotType = &st
				} else {
					si := i
					slotIdx = &si
				}
				playerMap[pid] = playerRow{
					playerID:         pid,
					points:           roundTo(pts, 2),
					isStarter:        1,
					starterSlotIndex: slotIdx,
					starterSlotType:  slotType,
				}
			}

			// Add all rostered / scored non-starter players as bench.
			addBench := func(pid string) {
				pid = strings.TrimSpace(pid)
				if pid == "" || pid == "0" {
					return
				}
				if _, exists := playerMap[pid]; exists {
					return
				}
				pts := m.PlayersPoints[pid]
				playerMap[pid] = playerRow{
					playerID:  pid,
					points:    roundTo(pts, 2),
					isStarter: 0,
				}
			}
			for _, pid := range m.Players {
				addBench(pid)
			}
			for pid := range m.PlayersPoints {
				addBench(pid)
			}

			benchSum := 0.0
			rosterScores := make([]PlayerScore, 0, len(playerMap))
			pRows := make([]playerRow, 0, len(playerMap))
			for _, pr := range playerMap {
				pRows = append(pRows, pr)
				if pr.isStarter == 0 {
					benchSum += pr.points
				}
				rosterScores = append(rosterScores, PlayerScore{
					PlayerID:  pr.playerID,
					Points:    pr.points,
					Positions: players.positions[pr.playerID],
				})
			}
			benchPts := roundTo(benchSum, 2)
			optimalPts := ComputeOptimalPoints(starterSlotTypes, rosterScores)

			var (
				matchupIDArg  any
				gameType      = "bye"
				oppRosterArg  any
				oppManagerArg any
				oppPointsArg  any
				result        = "BYE"
			)
			if m.MatchupID != nil {
				if info, ok := teamGameByRoster[m.RosterID]; ok {
					matchupIDArg = info.matchupID
					gameType = info.gameType
					if info.oppRoster != nil {
						oppRosterArg = *info.oppRoster
					}
					oppManagerArg = nullIfEmpty(info.oppManager)
					if info.oppPoints != nil {
						oppPointsArg = *info.oppPoints
					}
					result = info.result
				}
			}

			if _, err := tx.ExecContext(ctx, `
				INSERT INTO team_weeks (
					league_id, week, roster_id, manager_id, matchup_id,
					game_type, opponent_roster_id, opponent_manager_id,
					points, custom_points, effective_points, opponent_points,
					result, bench_points, optimal_points
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			`,
				leagueID, week, m.RosterID, nullIfEmpty(mgrID), matchupIDArg,
				gameType, oppRosterArg, oppManagerArg,
				roundTo(m.Points, 2), m.CustomPoints, effPts, oppPointsArg,
				result, benchPts, optimalPts,
			); err != nil {
				return stats, fmt.Errorf("insert team_week (%s, w=%d, r=%d): %w", leagueID, week, m.RosterID, err)
			}
			stats.teamWeeks++

			sort.Slice(pRows, func(i, j int) bool {
				if pRows[i].isStarter != pRows[j].isStarter {
					return pRows[i].isStarter > pRows[j].isStarter
				}
				if pRows[i].starterSlotIndex != nil && pRows[j].starterSlotIndex != nil && *pRows[i].starterSlotIndex != *pRows[j].starterSlotIndex {
					return *pRows[i].starterSlotIndex < *pRows[j].starterSlotIndex
				}
				return pRows[i].playerID < pRows[j].playerID
			})

			for _, pr := range pRows {
				if err := ensurePlayerInTx(ctx, tx, players, pr.playerID, "", "", ""); err != nil {
					return stats, err
				}
				if _, err := tx.ExecContext(ctx, `
					INSERT INTO team_week_players (
						league_id, week, roster_id, player_id, points,
						is_starter, starter_slot_index, starter_slot_type
					) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
				`,
					leagueID, week, m.RosterID, pr.playerID, pr.points,
					pr.isStarter, pr.starterSlotIndex, pr.starterSlotType,
				); err != nil {
					return stats, fmt.Errorf("insert team_week_player (%s, w=%d, r=%d, p=%s): %w", leagueID, week, m.RosterID, pr.playerID, err)
				}
				stats.teamWeekPlayers++
			}
		}
	}

	// 6. Insert drafts, draft_slots, and draft_picks.
	for _, ld := range loadedDrafts {
		d := ld.detail
		var ds rawDraftSettings
		if !isNullOrEmptyJSON(d.Settings) {
			_ = json.Unmarshal(d.Settings, &ds)
		}
		teamsCount := ds.Teams
		if teamsCount <= 0 {
			teamsCount = lm.raw.TotalRosters
		}
		draftSeason := parseSeasonInt(d.Season, lm.seasonInt)
		draftType := strings.TrimSpace(d.Type)
		if draftType == "" {
			draftType = "snake"
		}
		draftStatus := strings.TrimSpace(d.Status)
		if draftStatus == "" {
			draftStatus = "unknown"
		}

		if _, err := tx.ExecContext(ctx, `
			INSERT INTO drafts (
				draft_id, league_id, season, status, draft_type,
				rounds, teams, reversal_round, pick_timer,
				start_time, last_picked, settings_json, metadata_json
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`,
			d.DraftID, leagueID, draftSeason, draftStatus, draftType,
			ds.Rounds, teamsCount, ds.ReversalRound, ds.PickTimer,
			d.StartTime, d.LastPicked, rawJSONOrNil(d.Settings), rawJSONOrNil(d.Metadata),
		); err != nil {
			return stats, fmt.Errorf("insert draft %s: %w", d.DraftID, err)
		}
		stats.drafts++

		// Build draft_slots from slot_to_roster_id and draft_order.
		slotToRoster := make(map[int]int, len(d.SlotToRosterID))
		slotSet := make(map[int]struct{}, teamsCount)
		for s := 1; s <= teamsCount; s++ {
			slotSet[s] = struct{}{}
		}
		for k, rid := range d.SlotToRosterID {
			if slot, err := strconv.Atoi(strings.TrimSpace(k)); err == nil && slot > 0 {
				slotToRoster[slot] = rid
				slotSet[slot] = struct{}{}
			}
		}
		slotToUser := make(map[int]string, len(d.DraftOrder))
		for uid, slot := range d.DraftOrder {
			uid = strings.TrimSpace(uid)
			if uid != "" && slot > 0 {
				slotToUser[slot] = uid
				slotSet[slot] = struct{}{}
			}
		}

		slots := make([]int, 0, len(slotSet))
		for s := range slotSet {
			slots = append(slots, s)
		}
		sort.Ints(slots)

		for _, s := range slots {
			rid := slotToRoster[s]
			uid := slotToUser[s]
			if uid == "" && rid > 0 {
				uid = rosterOwner[rid]
			}
			var mgrID string
			if uid != "" {
				mgrID = n.cfg.CanonicalManagerID(uid)
				if err := n.ensureUserInTx(ctx, tx, uid, userByID[uid]); err != nil {
					return stats, err
				}
			} else if rid > 0 {
				mgrID = rosterManager[rid]
			}

			// Skip completely empty slots when neither roster_id nor user_id is populated.
			if rid == 0 && uid == "" {
				continue
			}

			if _, err := tx.ExecContext(ctx, `
				INSERT INTO draft_slots (draft_id, draft_slot, roster_id, sleeper_user_id, manager_id)
				VALUES (?, ?, ?, ?, ?)
			`, d.DraftID, s, nullIfZeroInt(rid), nullIfEmpty(uid), nullIfEmpty(mgrID)); err != nil {
				return stats, fmt.Errorf("insert draft_slot (%s, %d): %w", d.DraftID, s, err)
			}
		}

		// Insert draft_picks.
		picks := append([]rawDraftPick(nil), ld.picks...)
		sort.Slice(picks, func(i, j int) bool {
			return picks[i].PickNo < picks[j].PickNo
		})

		for _, p := range picks {
			pid := strings.TrimSpace(p.PlayerID)
			if pid == "" {
				continue
			}
			snapName := strings.TrimSpace(strings.TrimSpace(p.Metadata.FirstName) + " " + strings.TrimSpace(p.Metadata.LastName))
			if err := ensurePlayerInTx(ctx, tx, players, pid, snapName, p.Metadata.Position, p.Metadata.Team); err != nil {
				return stats, err
			}

			pickedBy := strings.TrimSpace(p.PickedBy)
			var mgrID string
			if pickedBy != "" {
				mgrID = n.cfg.CanonicalManagerID(pickedBy)
				if err := n.ensureUserInTx(ctx, tx, pickedBy, userByID[pickedBy]); err != nil {
					return stats, err
				}
			} else {
				mgrID = rosterManager[p.RosterID]
			}

			pickInRound := ComputePickInRound(p.PickNo, p.Round, p.DraftSlot, teamsCount, draftType, ds.ReversalRound)
			isKeeper := CoerceKeeperFlag(p.IsKeeper)

			if _, err := tx.ExecContext(ctx, `
				INSERT INTO draft_picks (
					draft_id, pick_no, league_id, round, draft_slot, pick_in_round,
					roster_id, picked_by_user_id, manager_id, player_id, is_keeper,
					player_name_snapshot, position_snapshot, nfl_team_snapshot, years_exp_snapshot
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			`,
				d.DraftID, p.PickNo, leagueID, p.Round, p.DraftSlot, pickInRound,
				p.RosterID, nullIfEmpty(pickedBy), nullIfEmpty(mgrID), pid, isKeeper,
				nullIfEmpty(snapName), nullIfEmpty(p.Metadata.Position), nullIfEmpty(p.Metadata.Team), p.Metadata.YearsExp.Ptr(),
			); err != nil {
				return stats, fmt.Errorf("insert draft_pick (%s, #%d): %w", d.DraftID, p.PickNo, err)
			}
			stats.draftPicks++
		}
	}

	// 7. Insert transactions, transaction_rosters, and transaction_assets (keeping ALL statuses including failed).
	seenTx := make(map[string]struct{})
	for _, tp := range txPayloads {
		if isNullOrEmptyJSON(tp.payload) {
			continue
		}
		var txs []rawTransaction
		if err := json.Unmarshal(tp.payload, &txs); err != nil {
			return stats, fmt.Errorf("unmarshal transactions (%s, week %d): %w", leagueID, tp.num, err)
		}
		sort.Slice(txs, func(i, j int) bool {
			return txs[i].TransactionID < txs[j].TransactionID
		})

		week := tp.num
		for _, t := range txs {
			txID := strings.TrimSpace(t.TransactionID)
			if txID == "" {
				continue
			}
			if _, dup := seenTx[txID]; dup {
				continue
			}
			seenTx[txID] = struct{}{}

			creatorID := strings.TrimSpace(t.Creator)
			var creatorMgr string
			if creatorID != "" {
				creatorMgr = n.cfg.CanonicalManagerID(creatorID)
				if err := n.ensureUserInTx(ctx, tx, creatorID, userByID[creatorID]); err != nil {
					return stats, err
				}
			}

			var waiverBid, waiverSeq *int
			if t.Settings != nil {
				waiverBid = t.Settings.WaiverBid
				waiverSeq = t.Settings.Seq
			}
			var notes string
			if t.Metadata != nil {
				notes = t.Metadata.Notes
			}

			if _, err := tx.ExecContext(ctx, `
				INSERT INTO transactions (
					transaction_id, league_id, week, leg, type, status,
					creator_user_id, creator_manager_id, waiver_bid, waiver_seq,
					created_at, status_updated_at, notes
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			`,
				txID, leagueID, week, t.Leg, strings.TrimSpace(t.Type), strings.TrimSpace(t.Status),
				nullIfEmpty(creatorID), nullIfEmpty(creatorMgr), waiverBid, waiverSeq,
				t.Created, t.StatusUpdated, nullIfEmpty(notes),
			); err != nil {
				return stats, fmt.Errorf("insert transaction %s: %w", txID, err)
			}
			stats.transactions++

			// Insert transaction_rosters (union of roster_ids and consenter_ids).
			consentedSet := make(map[int]bool, len(t.ConsenterIDs))
			rosterSet := make(map[int]struct{}, len(t.RosterIDs)+len(t.ConsenterIDs))
			for _, rid := range t.RosterIDs {
				rosterSet[rid] = struct{}{}
			}
			for _, rid := range t.ConsenterIDs {
				consentedSet[rid] = true
				rosterSet[rid] = struct{}{}
			}
			txRosters := make([]int, 0, len(rosterSet))
			for rid := range rosterSet {
				txRosters = append(txRosters, rid)
			}
			sort.Ints(txRosters)
			for _, rid := range txRosters {
				consented := 0
				if consentedSet[rid] {
					consented = 1
				}
				if _, err := tx.ExecContext(ctx, `
					INSERT INTO transaction_rosters (transaction_id, roster_id, consented)
					VALUES (?, ?, ?)
				`, txID, rid, consented); err != nil {
					return stats, fmt.Errorf("insert transaction_roster (%s, %d): %w", txID, rid, err)
				}
			}

			// Flatten transaction_assets: adds, drops, draft_picks, waiver_budget.
			isTrade := strings.EqualFold(strings.TrimSpace(t.Type), "trade")

			addPIDs := sortedStringIntKeys(t.Adds)
			for _, pid := range addPIDs {
				if err := ensurePlayerInTx(ctx, tx, players, pid, "", "", ""); err != nil {
					return stats, err
				}
				rid := t.Adds[pid]
				var counterparty any
				if isTrade {
					if sender, ok := t.Drops[pid]; ok && sender != rid {
						counterparty = sender
					}
				}
				if _, err := tx.ExecContext(ctx, `
					INSERT INTO transaction_assets (
						transaction_id, asset_type, direction, roster_id,
						counterparty_roster_id, player_id,
						pick_season, pick_round, pick_original_roster_id, faab_amount
					) VALUES (?, 'player', 'add', ?, ?, ?, NULL, NULL, NULL, NULL)
				`, txID, rid, counterparty, pid); err != nil {
					return stats, fmt.Errorf("insert tx asset add (%s, %s): %w", txID, pid, err)
				}
				stats.transactionAssets++
			}

			dropPIDs := sortedStringIntKeys(t.Drops)
			for _, pid := range dropPIDs {
				if err := ensurePlayerInTx(ctx, tx, players, pid, "", "", ""); err != nil {
					return stats, err
				}
				rid := t.Drops[pid]
				var counterparty any
				if isTrade {
					if receiver, ok := t.Adds[pid]; ok && receiver != rid {
						counterparty = receiver
					}
				}
				if _, err := tx.ExecContext(ctx, `
					INSERT INTO transaction_assets (
						transaction_id, asset_type, direction, roster_id,
						counterparty_roster_id, player_id,
						pick_season, pick_round, pick_original_roster_id, faab_amount
					) VALUES (?, 'player', 'drop', ?, ?, ?, NULL, NULL, NULL, NULL)
				`, txID, rid, counterparty, pid); err != nil {
					return stats, fmt.Errorf("insert tx asset drop (%s, %s): %w", txID, pid, err)
				}
				stats.transactionAssets++
			}

			txPicks := append([]rawTradedPick(nil), t.DraftPicks...)
			sort.Slice(txPicks, func(i, j int) bool {
				if txPicks[i].Season != txPicks[j].Season {
					return txPicks[i].Season < txPicks[j].Season
				}
				if txPicks[i].Round != txPicks[j].Round {
					return txPicks[i].Round < txPicks[j].Round
				}
				if txPicks[i].RosterID != txPicks[j].RosterID {
					return txPicks[i].RosterID < txPicks[j].RosterID
				}
				if txPicks[i].PreviousOwnerID != txPicks[j].PreviousOwnerID {
					return txPicks[i].PreviousOwnerID < txPicks[j].PreviousOwnerID
				}
				return txPicks[i].OwnerID < txPicks[j].OwnerID
			})
			for _, dp := range txPicks {
				pickSeason := parseSeasonInt(dp.Season, lm.seasonInt)
				// Receiver side ('add').
				if _, err := tx.ExecContext(ctx, `
					INSERT INTO transaction_assets (
						transaction_id, asset_type, direction, roster_id,
						counterparty_roster_id, player_id,
						pick_season, pick_round, pick_original_roster_id, faab_amount
					) VALUES (?, 'draft_pick', 'add', ?, ?, NULL, ?, ?, ?, NULL)
				`, txID, dp.OwnerID, nullIfZeroInt(dp.PreviousOwnerID), pickSeason, dp.Round, dp.RosterID); err != nil {
					return stats, fmt.Errorf("insert tx asset pick add (%s): %w", txID, err)
				}
				stats.transactionAssets++

				// Sender side ('drop').
				if dp.PreviousOwnerID > 0 {
					if _, err := tx.ExecContext(ctx, `
						INSERT INTO transaction_assets (
							transaction_id, asset_type, direction, roster_id,
							counterparty_roster_id, player_id,
							pick_season, pick_round, pick_original_roster_id, faab_amount
						) VALUES (?, 'draft_pick', 'drop', ?, ?, NULL, ?, ?, ?, NULL)
					`, txID, dp.PreviousOwnerID, nullIfZeroInt(dp.OwnerID), pickSeason, dp.Round, dp.RosterID); err != nil {
						return stats, fmt.Errorf("insert tx asset pick drop (%s): %w", txID, err)
					}
					stats.transactionAssets++
				}
			}

			txFAAB := append([]rawTransactionFAAB(nil), t.WaiverBudget...)
			sort.Slice(txFAAB, func(i, j int) bool {
				if txFAAB[i].Sender != txFAAB[j].Sender {
					return txFAAB[i].Sender < txFAAB[j].Sender
				}
				if txFAAB[i].Receiver != txFAAB[j].Receiver {
					return txFAAB[i].Receiver < txFAAB[j].Receiver
				}
				return txFAAB[i].Amount < txFAAB[j].Amount
			})
			for _, wb := range txFAAB {
				// Receiver side ('add').
				if _, err := tx.ExecContext(ctx, `
					INSERT INTO transaction_assets (
						transaction_id, asset_type, direction, roster_id,
						counterparty_roster_id, player_id,
						pick_season, pick_round, pick_original_roster_id, faab_amount
					) VALUES (?, 'faab', 'add', ?, ?, NULL, NULL, NULL, NULL, ?)
				`, txID, wb.Receiver, nullIfZeroInt(wb.Sender), wb.Amount); err != nil {
					return stats, fmt.Errorf("insert tx asset faab add (%s): %w", txID, err)
				}
				stats.transactionAssets++

				// Sender side ('drop').
				if _, err := tx.ExecContext(ctx, `
					INSERT INTO transaction_assets (
						transaction_id, asset_type, direction, roster_id,
						counterparty_roster_id, player_id,
						pick_season, pick_round, pick_original_roster_id, faab_amount
					) VALUES (?, 'faab', 'drop', ?, ?, NULL, NULL, NULL, NULL, ?)
				`, txID, wb.Sender, nullIfZeroInt(wb.Receiver), wb.Amount); err != nil {
					return stats, fmt.Errorf("insert tx asset faab drop (%s): %w", txID, err)
				}
				stats.transactionAssets++
			}
		}
	}

	// 8. Insert traded_picks.
	if !isNullOrEmptyJSON(tradedPicksRaw) {
		var tradedPicks []rawTradedPick
		if err := json.Unmarshal(tradedPicksRaw, &tradedPicks); err != nil {
			return stats, fmt.Errorf("unmarshal traded_picks for %s: %w", leagueID, err)
		}
		for _, tp := range tradedPicks {
			if !validRosters[tp.RosterID] || !validRosters[tp.OwnerID] {
				continue
			}
			pickSeason := parseSeasonInt(tp.Season, lm.seasonInt)
			var prevOwner any
			if tp.PreviousOwnerID > 0 && validRosters[tp.PreviousOwnerID] {
				prevOwner = tp.PreviousOwnerID
			}
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO traded_picks (
					league_id, season, round, original_roster_id,
					owner_roster_id, previous_owner_roster_id,
					owner_manager_id, original_manager_id
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT(league_id, season, round, original_roster_id) DO UPDATE SET
					owner_roster_id          = excluded.owner_roster_id,
					previous_owner_roster_id = excluded.previous_owner_roster_id,
					owner_manager_id         = excluded.owner_manager_id,
					original_manager_id      = excluded.original_manager_id
			`,
				leagueID, pickSeason, tp.Round, tp.RosterID,
				tp.OwnerID, prevOwner,
				nullIfEmpty(rosterManager[tp.OwnerID]),
				nullIfEmpty(rosterManager[tp.RosterID]),
			); err != nil {
				return stats, fmt.Errorf("insert traded_pick (%s, %d, r%d, orig=%d): %w", leagueID, pickSeason, tp.Round, tp.RosterID, err)
			}
			stats.tradedPicks++
		}
	}

	if err := tx.Commit(); err != nil {
		return stats, fmt.Errorf("commit tx for league %s: %w", leagueID, err)
	}

	return stats, nil
}

func clearLeagueInTx(ctx context.Context, tx *sql.Tx, leagueID string) error {
	deletes := []string{
		`DELETE FROM transaction_assets WHERE transaction_id IN (SELECT transaction_id FROM transactions WHERE league_id = ?)`,
		`DELETE FROM transaction_rosters WHERE transaction_id IN (SELECT transaction_id FROM transactions WHERE league_id = ?)`,
		`DELETE FROM transactions WHERE league_id = ?`,
		`DELETE FROM traded_picks WHERE league_id = ?`,
		`DELETE FROM draft_picks WHERE league_id = ?`,
		`DELETE FROM draft_slots WHERE draft_id IN (SELECT draft_id FROM drafts WHERE league_id = ?)`,
		`DELETE FROM drafts WHERE league_id = ?`,
		`DELETE FROM team_week_players WHERE league_id = ?`,
		`DELETE FROM team_weeks WHERE league_id = ?`,
		`DELETE FROM matchups WHERE league_id = ?`,
		`DELETE FROM bracket_matches WHERE league_id = ?`,
		`DELETE FROM season_team_co_owners WHERE league_id = ?`,
		`DELETE FROM season_teams WHERE league_id = ?`,
		`DELETE FROM league_scoring_rules WHERE league_id = ?`,
		`DELETE FROM league_roster_slots WHERE league_id = ?`,
		`DELETE FROM league_divisions WHERE league_id = ?`,
		`DELETE FROM leagues WHERE league_id = ?`,
	}
	for _, stmt := range deletes {
		if _, err := tx.ExecContext(ctx, stmt, leagueID); err != nil {
			return fmt.Errorf("clear league %s (%s): %w", leagueID, stmt, err)
		}
	}
	return nil
}

func insertLeagueAndRulesInTx(ctx context.Context, tx *sql.Tx, lm leagueMeta) error {
	leagueID := lm.raw.LeagueID
	prevID := strings.TrimSpace(lm.raw.PreviousLeagueID)
	if prevID == "0" {
		prevID = ""
	}
	isSupp := 0
	if lm.isSupplemental {
		isSupp = 1
	}
	startWeek := lm.settings.StartWeek
	if startWeek <= 0 {
		startWeek = 1
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO leagues (
			league_id, season, name, status, league_type,
			previous_league_id, is_supplemental, total_rosters, divisions_count,
			start_week, playoff_week_start, final_leg, playoff_teams, playoff_type,
			max_keepers, waiver_type, waiver_budget, trade_deadline,
			settings_json, metadata_json
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		leagueID,
		lm.seasonInt,
		strings.TrimSpace(lm.raw.Name),
		strings.TrimSpace(lm.raw.Status),
		lm.settings.Type,
		nullIfEmpty(prevID),
		isSupp,
		lm.raw.TotalRosters,
		lm.settings.Divisions,
		startWeek,
		lm.settings.PlayoffWeekStart,
		lm.settings.Leg,
		lm.settings.PlayoffTeams,
		lm.settings.PlayoffType,
		lm.settings.MaxKeepers,
		lm.settings.WaiverType,
		lm.settings.WaiverBudget,
		lm.settings.TradeDeadline,
		rawJSONOrNil(lm.raw.Settings),
		rawJSONOrNil(lm.raw.Metadata),
	); err != nil {
		return fmt.Errorf("insert league %s: %w", leagueID, err)
	}

	// Extract league_divisions from metadata.division_1..N.
	if !isNullOrEmptyJSON(lm.raw.Metadata) {
		var meta map[string]any
		if err := json.Unmarshal(lm.raw.Metadata, &meta); err == nil {
			type divEntry struct {
				id   int
				name string
			}
			var divs []divEntry
			for k, v := range meta {
				if !strings.HasPrefix(k, "division_") {
					continue
				}
				idStr := strings.TrimPrefix(k, "division_")
				divID, err := strconv.Atoi(idStr)
				if err != nil || divID <= 0 {
					continue
				}
				nameStr, ok := v.(string)
				if !ok {
					continue
				}
				nameStr = strings.TrimSpace(nameStr)
				if nameStr == "" {
					continue
				}
				divs = append(divs, divEntry{id: divID, name: nameStr})
			}
			sort.Slice(divs, func(i, j int) bool { return divs[i].id < divs[j].id })
			for _, d := range divs {
				if _, err := tx.ExecContext(ctx, `
					INSERT INTO league_divisions (league_id, division_id, name)
					VALUES (?, ?, ?)
				`, leagueID, d.id, d.name); err != nil {
					return fmt.Errorf("insert league_division (%s, %d): %w", leagueID, d.id, err)
				}
			}
		}
	}

	// Insert league_roster_slots preserving exact array order (is_starter = 1 when slot_type != 'BN').
	for i, rawPos := range lm.raw.RosterPositions {
		slotType := strings.TrimSpace(rawPos)
		isStarter := 1
		if strings.EqualFold(slotType, "BN") {
			isStarter = 0
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO league_roster_slots (league_id, slot_index, slot_type, is_starter)
			VALUES (?, ?, ?, ?)
		`, leagueID, i, slotType, isStarter); err != nil {
			return fmt.Errorf("insert league_roster_slot (%s, %d): %w", leagueID, i, err)
		}
	}

	// Insert league_scoring_rules with points_norm rounded to 4 decimal places and points_raw preserved.
	statKeys := make([]string, 0, len(lm.raw.ScoringSettings))
	for k := range lm.raw.ScoringSettings {
		statKeys = append(statKeys, k)
	}
	sort.Strings(statKeys)
	for _, k := range statKeys {
		rawVal := lm.raw.ScoringSettings[k]
		normVal := RoundScoringPoints(rawVal)
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO league_scoring_rules (league_id, stat_key, points_norm, points_raw)
			VALUES (?, ?, ?, ?)
		`, leagueID, k, normVal, rawVal); err != nil {
			return fmt.Errorf("insert league_scoring_rule (%s, %s): %w", leagueID, k, err)
		}
	}

	return nil
}

func parseBracketRecords(winnersRaw, losersRaw []byte, playoffWeekStart int) ([]BracketMatchRecord, error) {
	var out []BracketMatchRecord
	parseOne := func(bracketType string, raw []byte) error {
		if isNullOrEmptyJSON(raw) {
			return nil
		}
		var matches []rawBracketMatch
		if err := json.Unmarshal(raw, &matches); err != nil {
			return fmt.Errorf("unmarshal %s_bracket: %w", bracketType, err)
		}
		sort.Slice(matches, func(i, j int) bool {
			return matches[i].M < matches[j].M
		})
		for _, m := range matches {
			rec := BracketMatchRecord{
				BracketType:      bracketType,
				MatchNum:         m.M,
				Round:            m.R,
				Week:             BracketWeek(playoffWeekStart, m.R),
				T1RosterID:       m.T1,
				T2RosterID:       m.T2,
				WinnerRosterID:   m.W,
				LoserRosterID:    m.L,
				PlacementRank:    m.P,
				T1OriginalRoster: m.T1Original,
				T2OriginalRoster: m.T2Original,
			}
			if m.T1From != nil {
				if m.T1From.W != nil {
					v := *m.T1From.W
					o := "w"
					rec.T1FromMatch = &v
					rec.T1FromOutcome = &o
				} else if m.T1From.L != nil {
					v := *m.T1From.L
					o := "l"
					rec.T1FromMatch = &v
					rec.T1FromOutcome = &o
				}
			}
			if m.T2From != nil {
				if m.T2From.W != nil {
					v := *m.T2From.W
					o := "w"
					rec.T2FromMatch = &v
					rec.T2FromOutcome = &o
				} else if m.T2From.L != nil {
					v := *m.T2From.L
					o := "l"
					rec.T2FromMatch = &v
					rec.T2FromOutcome = &o
				}
			}
			out = append(out, rec)
		}
		return nil
	}

	if err := parseOne("winners", winnersRaw); err != nil {
		return nil, err
	}
	if err := parseOne("losers", losersRaw); err != nil {
		return nil, err
	}
	return out, nil
}

func validRosterPtr(p *int, valid map[int]bool) any {
	if p == nil || *p <= 0 || !valid[*p] {
		return nil
	}
	return *p
}

func sortedStringIntKeys(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func rawJSONOrNil(raw json.RawMessage) any {
	if isNullOrEmptyJSON(raw) {
		return nil
	}
	return strings.TrimSpace(string(raw))
}

func parseSeasonInt(s string, fallback int) int {
	if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil && n > 0 {
		return n
	}
	return fallback
}

// earliestPlayedMatchupWeek inspects preloaded matchup payloads and returns the
// smallest positive week number containing at least one played matchup (non-null
// matchup_id or non-zero points), or 0 if none exist.
func earliestPlayedMatchupWeek(payloads []numberedPayload) int {
	earliest := 0
	for _, wp := range payloads {
		if wp.num <= 0 || isNullOrEmptyJSON(wp.payload) {
			continue
		}
		var rows []rawMatchup
		if err := json.Unmarshal(wp.payload, &rows); err != nil || len(rows) == 0 {
			continue
		}
		played := false
		for _, m := range rows {
			if m.MatchupID != nil || m.Points != 0 || m.CustomPoints != nil {
				played = true
				break
			}
		}
		if played && (earliest == 0 || wp.num < earliest) {
			earliest = wp.num
		}
	}
	return earliest
}
