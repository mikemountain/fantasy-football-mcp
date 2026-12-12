package normalize

import "sort"

// TeamStandingInput holds the season team stats needed to derive regular-season
// ranks and final standings.
type TeamStandingInput struct {
	RosterID    int
	Wins        int
	Losses      int
	Ties        int
	Fpts        float64
	FptsAgainst float64
}

// BracketMatchRecord holds normalized bracket match info used for standings derivation
// and playoff matchup classification.
type BracketMatchRecord struct {
	BracketType      string // "winners" or "losers"
	MatchNum         int
	Round            int
	Week             *int
	T1RosterID       *int
	T2RosterID       *int
	WinnerRosterID   *int
	LoserRosterID    *int
	PlacementRank    *int
	T1FromMatch      *int
	T1FromOutcome    *string
	T2FromMatch      *int
	T2FromOutcome    *string
	T1OriginalRoster *int
	T2OriginalRoster *int
}

// SeasonStanding holds derived standing fields for a single roster in a season.
type SeasonStanding struct {
	RegularSeasonRank *int
	MadePlayoffs      *int // nil when not yet determined; 0 or 1 once determined
	FinalStanding     *int // nil for incomplete/in-season brackets
	IsChampion        int  // 1 for champion of completed winners bracket, else 0
}

// StandingsLeagueInfo carries league-level settings needed to interpret brackets.
type StandingsLeagueInfo struct {
	Status           string
	TotalRosters     int
	PlayoffTeams     int
	PlayoffType      int // 0 = toilet bowl (losers advance in losers_bracket), 1 = consolation (winners advance)
	PlayoffWeekStart int
	FinalLeg         int
}

// DeriveSeasonStandings derives regular_season_rank, made_playoffs, final_standing,
// and is_champion for every roster in teams.
//
// For in-season / incomplete leagues whose playoff brackets are not yet complete,
// FinalStanding is left nil and IsChampion is 0.
func DeriveSeasonStandings(
	league StandingsLeagueInfo,
	teams []TeamStandingInput,
	brackets []BracketMatchRecord,
) map[int]SeasonStanding {
	out := make(map[int]SeasonStanding, len(teams))
	if len(teams) == 0 {
		return out
	}

	// 1. Compute regular_season_rank (1..N) when at least one game has been played.
	hasGames := false
	for _, t := range teams {
		if t.Wins+t.Losses+t.Ties > 0 {
			hasGames = true
			break
		}
	}

	sortedTeams := append([]TeamStandingInput(nil), teams...)
	sort.Slice(sortedTeams, func(i, j int) bool {
		ti, tj := sortedTeams[i], sortedTeams[j]
		gi := ti.Wins + ti.Losses + ti.Ties
		gj := tj.Wins + tj.Losses + tj.Ties
		var pctI, pctJ float64
		if gi > 0 {
			pctI = (float64(ti.Wins) + 0.5*float64(ti.Ties)) / float64(gi)
		}
		if gj > 0 {
			pctJ = (float64(tj.Wins) + 0.5*float64(tj.Ties)) / float64(gj)
		}
		if pctI != pctJ {
			return pctI > pctJ
		}
		if ti.Wins != tj.Wins {
			return ti.Wins > tj.Wins
		}
		if ti.Fpts != tj.Fpts {
			return ti.Fpts > tj.Fpts
		}
		if ti.FptsAgainst != tj.FptsAgainst {
			return ti.FptsAgainst > tj.FptsAgainst
		}
		return ti.RosterID < tj.RosterID
	})

	regRankByRoster := make(map[int]int, len(sortedTeams))
	for i, t := range sortedTeams {
		st := SeasonStanding{}
		if hasGames {
			r := i + 1
			st.RegularSeasonRank = &r
			regRankByRoster[t.RosterID] = r
		} else {
			regRankByRoster[t.RosterID] = i + 1
		}
		out[t.RosterID] = st
	}

	// 2. Partition bracket matches and inspect completion state.
	var winnersMatches, losersMatches []BracketMatchRecord
	winnersParticipants := make(map[int]struct{})
	anyBracketResult := false
	champMatchExists := false
	champMatchComplete := false
	allWinnersPlacementsDone := true
	allLosersPlacementsDone := true

	for _, bm := range brackets {
		if bm.WinnerRosterID != nil || bm.LoserRosterID != nil {
			anyBracketResult = true
		}
		switch bm.BracketType {
		case "winners":
			winnersMatches = append(winnersMatches, bm)
			for _, ridPtr := range []*int{bm.T1RosterID, bm.T2RosterID, bm.WinnerRosterID, bm.LoserRosterID} {
				if ridPtr != nil && *ridPtr > 0 {
					winnersParticipants[*ridPtr] = struct{}{}
				}
			}
			if bm.PlacementRank != nil {
				if *bm.PlacementRank == 1 {
					champMatchExists = true
					if bm.WinnerRosterID != nil && bm.LoserRosterID != nil {
						champMatchComplete = true
					}
				}
				if bm.WinnerRosterID == nil || bm.LoserRosterID == nil {
					allWinnersPlacementsDone = false
				}
			}
		case "losers":
			losersMatches = append(losersMatches, bm)
			if bm.PlacementRank != nil {
				if bm.WinnerRosterID == nil || bm.LoserRosterID == nil {
					allLosersPlacementsDone = false
				}
			}
		}
	}

	isLeagueComplete := league.Status == "complete"
	bracketsComplete := isLeagueComplete || (champMatchExists && champMatchComplete && allWinnersPlacementsDone && allLosersPlacementsDone)

	// 3. Determine made_playoffs once playoffs have started or finished.
	playoffsDetermined := bracketsComplete ||
		anyBracketResult ||
		(league.Status == "in_season" && league.PlayoffWeekStart > 0 && league.FinalLeg >= league.PlayoffWeekStart)

	if playoffsDetermined {
		if len(winnersParticipants) > 0 {
			for _, t := range teams {
				st := out[t.RosterID]
				v := 0
				if _, ok := winnersParticipants[t.RosterID]; ok {
					v = 1
				}
				st.MadePlayoffs = &v
				out[t.RosterID] = st
			}
		} else if isLeagueComplete && league.PlayoffTeams > 0 {
			for i, t := range sortedTeams {
				st := out[t.RosterID]
				v := 0
				if i < league.PlayoffTeams {
					v = 1
				}
				st.MadePlayoffs = &v
				out[t.RosterID] = st
			}
		}
	}

	// 4. Derive final_standing and is_champion only when brackets are complete.
	if !bracketsComplete {
		return out
	}

	// If league is marked complete but no bracket matches have winners yet (edge case),
	// still avoid fabricating champion from incomplete bracket unless bracket is empty.
	if len(winnersMatches) > 0 && champMatchExists && !champMatchComplete {
		return out
	}

	totalTeams := len(teams)
	if league.TotalRosters > totalTeams {
		totalTeams = league.TotalRosters
	}
	playoffCount := len(winnersParticipants)
	if playoffCount == 0 {
		playoffCount = league.PlayoffTeams
	}

	usedRank := make(map[int]bool, totalTeams)
	assignStanding := func(rosterID, rank int) {
		if rosterID <= 0 || rank <= 0 || rank > totalTeams {
			return
		}
		st, ok := out[rosterID]
		if !ok {
			return
		}
		r := rank
		st.FinalStanding = &r
		out[rosterID] = st
		usedRank[rank] = true
	}

	// Winners bracket placements: p=1 -> 1st/2nd, p=3 -> 3rd/4th, p=5 -> 5th/6th, ...
	for _, bm := range winnersMatches {
		if bm.PlacementRank == nil || bm.WinnerRosterID == nil || bm.LoserRosterID == nil {
			continue
		}
		p := *bm.PlacementRank
		assignStanding(*bm.WinnerRosterID, p)
		assignStanding(*bm.LoserRosterID, p+1)
		if p == 1 {
			if st, ok := out[*bm.WinnerRosterID]; ok {
				st.IsChampion = 1
				out[*bm.WinnerRosterID] = st
			}
		}
	}

	// Losers bracket placements:
	// - playoff_type == 0 (Toilet Bowl): losers advance toward last place (totalTeams).
	//   In Sleeper's losers_bracket, `w` is the team that lost the matchup and advanced toward
	//   last place: p=1 => w=totalTeams (12th), l=totalTeams-1 (11th); p=3 => w=10th, l=9th; p=5 => w=8th, l=7th.
	// - playoff_type == 1 (Consolation): winners advance toward best non-playoff rank (playoffCount+1).
	//   p=1 => w=7th, l=8th; p=3 => w=9th, l=10th; p=5 => w=11th, l=12th.
	for _, bm := range losersMatches {
		if bm.PlacementRank == nil || bm.WinnerRosterID == nil || bm.LoserRosterID == nil {
			continue
		}
		p := *bm.PlacementRank
		if league.PlayoffType == 0 {
			assignStanding(*bm.WinnerRosterID, totalTeams-p+1)
			assignStanding(*bm.LoserRosterID, totalTeams-p)
		} else {
			assignStanding(*bm.WinnerRosterID, playoffCount+p)
			assignStanding(*bm.LoserRosterID, playoffCount+p+1)
		}
	}

	// Fill any remaining unassigned rosters deterministically by playoff participation then regular-season rank.
	var unplaced []int
	for _, t := range sortedTeams {
		if out[t.RosterID].FinalStanding == nil {
			unplaced = append(unplaced, t.RosterID)
		}
	}
	if len(unplaced) > 0 {
		sort.Slice(unplaced, func(i, j int) bool {
			_, wi := winnersParticipants[unplaced[i]]
			_, wj := winnersParticipants[unplaced[j]]
			if wi != wj {
				return wi
			}
			return regRankByRoster[unplaced[i]] < regRankByRoster[unplaced[j]]
		})
		nextRank := 1
		for _, rid := range unplaced {
			for usedRank[nextRank] && nextRank <= totalTeams {
				nextRank++
			}
			if nextRank <= totalTeams {
				assignStanding(rid, nextRank)
				nextRank++
			}
		}
	}

	// If a completed league had no winners_bracket at all, rank 1 is champion.
	if len(winnersMatches) == 0 && isLeagueComplete {
		for rid, st := range out {
			if st.FinalStanding != nil && *st.FinalStanding == 1 {
				st.IsChampion = 1
				out[rid] = st
				break
			}
		}
	}

	return out
}
