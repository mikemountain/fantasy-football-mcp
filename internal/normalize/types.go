package normalize

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Result summarizes the outcome of a Silver normalization run.
type Result struct {
	PlayersNormalized      int
	ManagersNormalized     int
	AliasesNormalized      int
	LeaguesNormalized      int
	SeasonTeamsNormalized  int
	BracketMatches         int
	MatchupsNormalized     int
	TeamWeeksNormalized    int
	TeamWeekPlayers        int
	DraftsNormalized       int
	DraftPicksNormalized   int
	TransactionsNormalized int
	TransactionAssets      int
	TradedPicksNormalized  int
	NormalizedLeagueIDs    []string
	Duration               time.Duration
}

// flexInt unmarshals JSON numbers, numeric strings, or null into an *int.
type flexInt struct {
	Val   int
	Valid bool
}

func (f *flexInt) UnmarshalJSON(data []byte) error {
	s := strings.TrimSpace(string(data))
	if s == "" || s == "null" || s == `""` {
		f.Val = 0
		f.Valid = false
		return nil
	}
	if strings.HasPrefix(s, `"`) && strings.HasSuffix(s, `"`) {
		unq, err := strconv.Unquote(s)
		if err != nil {
			return err
		}
		unq = strings.TrimSpace(unq)
		if unq == "" {
			f.Val = 0
			f.Valid = false
			return nil
		}
		n, err := strconv.Atoi(unq)
		if err != nil {
			// Fall back to float parse if numeric string has decimals.
			fv, ferr := strconv.ParseFloat(unq, 64)
			if ferr != nil {
				f.Val = 0
				f.Valid = false
				return nil
			}
			f.Val = int(fv)
			f.Valid = true
			return nil
		}
		f.Val = n
		f.Valid = true
		return nil
	}
	var n int
	if err := json.Unmarshal(data, &n); err == nil {
		f.Val = n
		f.Valid = true
		return nil
	}
	var fv float64
	if err := json.Unmarshal(data, &fv); err == nil {
		f.Val = int(fv)
		f.Valid = true
		return nil
	}
	return fmt.Errorf("cannot parse %s as int", s)
}

func (f flexInt) Ptr() *int {
	if !f.Valid {
		return nil
	}
	v := f.Val
	return &v
}

// Raw Sleeper JSON structures (read exclusively from raw_sleeper_payloads).

type rawLeague struct {
	LeagueID         string             `json:"league_id"`
	Season           string             `json:"season"`
	Name             string             `json:"name"`
	Status           string             `json:"status"`
	PreviousLeagueID string             `json:"previous_league_id"`
	TotalRosters     int                `json:"total_rosters"`
	RosterPositions  []string           `json:"roster_positions"`
	ScoringSettings  map[string]float64 `json:"scoring_settings"`
	Settings         json.RawMessage    `json:"settings"`
	Metadata         json.RawMessage    `json:"metadata"`
}

type rawLeagueSettings struct {
	Type             *int `json:"type"`
	Divisions        int  `json:"divisions"`
	StartWeek        int  `json:"start_week"`
	PlayoffWeekStart *int `json:"playoff_week_start"`
	Leg              *int `json:"leg"`
	PlayoffTeams     *int `json:"playoff_teams"`
	PlayoffType      *int `json:"playoff_type"`
	MaxKeepers       *int `json:"max_keepers"`
	WaiverType       *int `json:"waiver_type"`
	WaiverBudget     *int `json:"waiver_budget"`
	TradeDeadline    *int `json:"trade_deadline"`
}

type rawUser struct {
	UserID      string            `json:"user_id"`
	DisplayName string            `json:"display_name"`
	Username    string            `json:"username"`
	Avatar      string            `json:"avatar"`
	IsOwner     *bool             `json:"is_owner"`
	Metadata    map[string]string `json:"metadata"`
}

type rawRoster struct {
	RosterID int               `json:"roster_id"`
	OwnerID  string            `json:"owner_id"`
	CoOwners []string          `json:"co_owners"`
	Settings rawRosterSettings `json:"settings"`
	Metadata map[string]string `json:"metadata"`
}

type rawRosterSettings struct {
	Division           int `json:"division"`
	Wins               int `json:"wins"`
	Losses             int `json:"losses"`
	Ties               int `json:"ties"`
	Fpts               int `json:"fpts"`
	FptsDecimal        int `json:"fpts_decimal"`
	FptsAgainst        int `json:"fpts_against"`
	FptsAgainstDecimal int `json:"fpts_against_decimal"`
	Ppts               int `json:"ppts"`
	PptsDecimal        int `json:"ppts_decimal"`
	WaiverBudgetUsed   int `json:"waiver_budget_used"`
}

type rawBracketFrom struct {
	W *int `json:"w"`
	L *int `json:"l"`
}

type rawBracketMatch struct {
	M          int             `json:"m"`
	R          int             `json:"r"`
	T1         *int            `json:"t1"`
	T2         *int            `json:"t2"`
	W          *int            `json:"w"`
	L          *int            `json:"l"`
	P          *int            `json:"p"`
	T1From     *rawBracketFrom `json:"t1_from"`
	T2From     *rawBracketFrom `json:"t2_from"`
	T1Original *int            `json:"t1_original"`
	T2Original *int            `json:"t2_original"`
}

type rawMatchup struct {
	RosterID       int                `json:"roster_id"`
	MatchupID      *int               `json:"matchup_id"`
	Points         float64            `json:"points"`
	CustomPoints   *float64           `json:"custom_points"`
	Starters       []string           `json:"starters"`
	StartersPoints []float64          `json:"starters_points"`
	Players        []string           `json:"players"`
	PlayersPoints  map[string]float64 `json:"players_points"`
}

type rawDraft struct {
	DraftID        string          `json:"draft_id"`
	LeagueID       string          `json:"league_id"`
	Season         string          `json:"season"`
	Status         string          `json:"status"`
	Type           string          `json:"type"`
	StartTime      *int64          `json:"start_time"`
	LastPicked     *int64          `json:"last_picked"`
	SlotToRosterID map[string]int  `json:"slot_to_roster_id"`
	DraftOrder     map[string]int  `json:"draft_order"`
	Settings       json.RawMessage `json:"settings"`
	Metadata       json.RawMessage `json:"metadata"`
}

type rawDraftSettings struct {
	Rounds        int  `json:"rounds"`
	Teams         int  `json:"teams"`
	ReversalRound int  `json:"reversal_round"`
	PickTimer     *int `json:"pick_timer"`
}

type rawDraftPick struct {
	DraftID   string               `json:"draft_id"`
	PickNo    int                  `json:"pick_no"`
	Round     int                  `json:"round"`
	DraftSlot int                  `json:"draft_slot"`
	RosterID  int                  `json:"roster_id"`
	PickedBy  string               `json:"picked_by"`
	PlayerID  string               `json:"player_id"`
	IsKeeper  *bool                `json:"is_keeper"`
	Metadata  rawDraftPickMetadata `json:"metadata"`
}

type rawDraftPickMetadata struct {
	FirstName string  `json:"first_name"`
	LastName  string  `json:"last_name"`
	Position  string  `json:"position"`
	Team      string  `json:"team"`
	YearsExp  flexInt `json:"years_exp"`
}

type rawTransaction struct {
	TransactionID string                     `json:"transaction_id"`
	Type          string                     `json:"type"`
	Status        string                     `json:"status"`
	Leg           *int                       `json:"leg"`
	Creator       string                     `json:"creator"`
	Created       *int64                     `json:"created"`
	StatusUpdated *int64                     `json:"status_updated"`
	RosterIDs     []int                      `json:"roster_ids"`
	ConsenterIDs  []int                      `json:"consenter_ids"`
	Adds          map[string]int             `json:"adds"`
	Drops         map[string]int             `json:"drops"`
	DraftPicks    []rawTradedPick            `json:"draft_picks"`
	WaiverBudget  []rawTransactionFAAB       `json:"waiver_budget"`
	Settings      *rawTransactionSettings    `json:"settings"`
	Metadata      *rawTransactionMetadata    `json:"metadata"`
}

type rawTransactionSettings struct {
	WaiverBid *int `json:"waiver_bid"`
	Seq       *int `json:"seq"`
}

type rawTransactionMetadata struct {
	Notes string `json:"notes"`
}

type rawTransactionFAAB struct {
	Sender   int `json:"sender"`
	Receiver int `json:"receiver"`
	Amount   int `json:"amount"`
}

type rawTradedPick struct {
	Season          string `json:"season"`
	Round           int    `json:"round"`
	RosterID        int    `json:"roster_id"`
	OwnerID         int    `json:"owner_id"`
	PreviousOwnerID int    `json:"previous_owner_id"`
}

type rawPlayer struct {
	PlayerID         string   `json:"player_id"`
	FullName         string   `json:"full_name"`
	FirstName        string   `json:"first_name"`
	LastName         string   `json:"last_name"`
	Position         string   `json:"position"`
	FantasyPositions []string `json:"fantasy_positions"`
	Team             string   `json:"team"`
	Status           string   `json:"status"`
	Active           bool     `json:"active"`
	InjuryStatus     string   `json:"injury_status"`
	Age              flexInt  `json:"age"`
	YearsExp         flexInt  `json:"years_exp"`
	Number           flexInt  `json:"number"`
	College          string   `json:"college"`
	SearchRank       flexInt  `json:"search_rank"`
	SearchFullName   string   `json:"search_full_name"`
}
