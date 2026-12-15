package stats_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"ffmcp/internal/stats"
)

// bid builds a waiver bid. Manager and player IDs are derived from the names.
func bid(season, week int, manager, player string, amount int, won bool) stats.WaiverBid {
	return stats.WaiverBid{
		TransactionID: fmt.Sprintf("tx_%d_%d_%s_%s", season, week, strings.ToLower(manager), strings.ToLower(player)),
		Season:        season, Week: week,
		ManagerID: "mgr_" + strings.ToLower(manager), Manager: manager,
		PlayerID: "p_" + strings.ToLower(player), Player: player,
		Bid: amount, Won: won,
	}
}

// Sleeper's notes on failed waiver claims, as they appear in data/league.db
// (eval/questions.md #15b counts them: 577, 213, 9 and 1 of 800).
const (
	noteOutbid = "This player was claimed by another owner."
	noteRoster = "Unfortunately, your roster will have too many players after this transaction."
	noteBudget = "You are over the budget for this transaction."
	noteDrop   = "One of the players you are trying to drop has already started playing."
)

// noted sets a bid's Sleeper note.
func noted(b stats.WaiverBid, notes string) stats.WaiverBid {
	b.Notes = notes
	return b
}

func TestClassifyWaiverFailure(t *testing.T) {
	tests := []struct {
		name  string
		notes string
		want  stats.WaiverFailure
	}{
		{"outbid by another owner", noteOutbid, stats.WaiverFailureLost},
		{"outbid, different case and spacing", "  this player was CLAIMED BY ANOTHER OWNER ", stats.WaiverFailureLost},
		// No note: the fixture's bids, and Sleeper's commonest failure.
		{"no note", "", stats.WaiverFailureLost},
		{"roster full", noteRoster, stats.WaiverFailureOther},
		{"over budget", noteBudget, stats.WaiverFailureOther},
		{"drop already playing", noteDrop, stats.WaiverFailureOther},
		// A message we don't know is more likely a new failure type than a new
		// wording for being outbid, so it is not counted as a waiver lost.
		{"unrecognised note", "Waivers are locked for this week.", stats.WaiverFailureOther},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := stats.ClassifyWaiverFailure(tt.notes); got != tt.want {
				t.Errorf("ClassifyWaiverFailure(%q) = %d, want %d", tt.notes, got, tt.want)
			}
		})
	}
}

func refs(names ...string) []stats.ManagerRef {
	out := make([]stats.ManagerRef, 0, len(names))
	for _, n := range names {
		out = append(out, stats.ManagerRef{ManagerID: "mgr_" + strings.ToLower(n), Name: n})
	}
	return out
}

// waiverManagerKeys renders managers as "name bids/won/lost spent contested overbid".
func waiverManagerKeys(ms []stats.ManagerWaivers) []string {
	keys := make([]string, 0, len(ms))
	for _, m := range ms {
		keys = append(keys, fmt.Sprintf("%s %d/%d/%d spent=%d contested=%d overbid=%d",
			m.Name, m.BidsPlaced, m.WaiversWon, m.WaiversLost, m.FAABSpent, m.ContestedWins, m.OverbidTotal))
	}
	return keys
}

// waiverClaimKeys renders claims as "season week player winner bid runner-up overbid bidders";
// "-" stands for a nil runner-up bid or overbid.
func waiverClaimKeys(cs []stats.WaiverClaim) []string {
	opt := func(p *int) string {
		if p == nil {
			return "-"
		}
		return fmt.Sprint(*p)
	}
	keys := make([]string, 0, len(cs))
	for _, c := range cs {
		runnerUp := c.RunnerUp
		if runnerUp == "" {
			runnerUp = "-"
		}
		keys = append(keys, fmt.Sprintf("%d W%d %s %s %d runner-up=%s@%s overbid=%s bidders=%d",
			c.Season, c.Week, c.Player, c.Manager, c.Bid, runnerUp, opt(c.RunnerUpBid), opt(c.Overbid), c.Bidders))
	}
	return keys
}

func TestWaiverActivity(t *testing.T) {
	tests := []struct {
		name         string
		managers     []stats.ManagerRef
		bids         []stats.WaiverBid
		wantManagers []string // waiverManagerKeys, in order
		wantClaims   []string // waiverClaimKeys, in order
		// wantFailedOther, when set, is FailedOther by manager name; every manager not
		// named must have 0. Unset leaves FailedOther unchecked.
		wantFailedOther map[string]int
	}{
		{
			// The fixture's Wade Waiver auction: 30 - 22 = 8. Michael's 10 is not the runner-up.
			// Order: bids placed desc, then FAAB spent desc, then name (Chris before Michael).
			// Daniel never bid: a zero row, last.
			name:     "overbid is the winning bid minus the highest losing bid",
			managers: refs("Michael", "Dave", "Daniel", "Chris"),
			bids: []stats.WaiverBid{
				bid(2025, 2, "Dave", "Wade", 30, true),
				bid(2025, 2, "Chris", "Wade", 22, false),
				bid(2025, 2, "Michael", "Wade", 10, false),
			},
			wantManagers: []string{
				"Dave 1/1/0 spent=30 contested=1 overbid=8",
				"Chris 1/0/1 spent=0 contested=0 overbid=0",
				"Michael 1/0/1 spent=0 contested=0 overbid=0",
				"Daniel 0/0/0 spent=0 contested=0 overbid=0",
			},
			wantClaims: []string{"2025 W2 Wade Dave 30 runner-up=Chris@22 overbid=8 bidders=3"},
		},
		{
			// The fixture's Fred Faab claim: nobody else bid, so there is no overbid (not 0)
			// and it is not a contested win.
			name:         "an uncontested claim has no runner-up and no overbid",
			managers:     refs("Chris"),
			bids:         []stats.WaiverBid{bid(2026, 3, "Chris", "Fred", 5, true)},
			wantManagers: []string{"Chris 1/1/0 spent=5 contested=0 overbid=0"},
			wantClaims:   []string{"2026 W3 Fred Chris 5 runner-up=-@- overbid=- bidders=1"},
		},
		{
			// Equal bids (Sleeper breaks the tie by waiver order): 20 - 20 = 0, still contested.
			name:     "a tied bid is contested with overbid 0",
			managers: refs("Ann", "Bob"),
			bids: []stats.WaiverBid{
				bid(2025, 1, "Ann", "Pat", 20, true),
				bid(2025, 1, "Bob", "Pat", 20, false),
			},
			wantManagers: []string{
				"Ann 1/1/0 spent=20 contested=1 overbid=0",
				"Bob 1/0/1 spent=0 contested=0 overbid=0",
			},
			wantClaims: []string{"2025 W1 Pat Ann 20 runner-up=Bob@20 overbid=0 bidders=2"},
		},
		{
			// $0 claims are common: 0 - 0 = 0.
			name:     "a $0 win over a $0 bid has overbid 0",
			managers: refs("Ann", "Bob"),
			bids: []stats.WaiverBid{
				bid(2025, 1, "Ann", "Pat", 0, true),
				bid(2025, 1, "Bob", "Pat", 0, false),
			},
			wantManagers: []string{
				"Ann 1/1/0 spent=0 contested=1 overbid=0",
				"Bob 1/0/1 spent=0 contested=0 overbid=0",
			},
			wantClaims: []string{"2025 W1 Pat Ann 0 runner-up=Bob@0 overbid=0 bidders=2"},
		},
		{
			// Bob's week 1 bid is a different auction from Ann's week 2 claim.
			name:     "a losing bid on the same player in another week is not the runner-up",
			managers: refs("Ann", "Bob"),
			bids: []stats.WaiverBid{
				bid(2025, 2, "Ann", "Pat", 15, true),
				bid(2025, 1, "Bob", "Pat", 12, false),
			},
			wantManagers: []string{
				"Ann 1/1/0 spent=15 contested=0 overbid=0",
				"Bob 1/0/1 spent=0 contested=0 overbid=0",
			},
			wantClaims: []string{"2025 W2 Pat Ann 15 runner-up=-@- overbid=- bidders=1"},
		},
		{
			// Same week number, different season: different auctions.
			name:     "a losing bid in the same week of another season is not the runner-up",
			managers: refs("Ann", "Bob"),
			bids: []stats.WaiverBid{
				bid(2025, 1, "Ann", "Pat", 10, true),
				bid(2026, 1, "Bob", "Pat", 8, false),
			},
			wantManagers: []string{
				"Ann 1/1/0 spent=10 contested=0 overbid=0",
				"Bob 1/0/1 spent=0 contested=0 overbid=0",
			},
			wantClaims: []string{"2025 W1 Pat Ann 10 runner-up=-@- overbid=- bidders=1"},
		},
		{
			// Every bid failed (e.g. the player was picked up as a free agent first):
			// the loss counts, but there is no won claim to list.
			name:     "an auction nobody won counts the losses and lists no claim",
			managers: refs("Bob"),
			bids:     []stats.WaiverBid{bid(2025, 1, "Bob", "Pat", 12, false)},
			wantManagers: []string{
				"Bob 1/0/1 spent=0 contested=0 overbid=0",
			},
			wantClaims: []string{},
		},
		{
			// Bob's 40 failed although it beat Ann's 10, so it failed for another reason
			// (budget, roster). The runner-up is the highest losing bid not above the
			// winner's: Cat 6, overbid 10 - 6 = 4. An overbid is never negative.
			name:     "a failed bid above the winning bid is not the runner-up",
			managers: refs("Ann", "Bob", "Cat"),
			bids: []stats.WaiverBid{
				bid(2025, 1, "Ann", "Pat", 10, true),
				bid(2025, 1, "Bob", "Pat", 40, false),
				bid(2025, 1, "Cat", "Pat", 6, false),
			},
			wantManagers: []string{
				"Ann 1/1/0 spent=10 contested=1 overbid=4",
				"Bob 1/0/1 spent=0 contested=0 overbid=0",
				"Cat 1/0/1 spent=0 contested=0 overbid=0",
			},
			// Bug 3: bidders is the winner plus the bids it beat, so Bob's 40 is not a
			// bidder either (was 3; the old count included a bid this test says failed
			// for another reason).
			wantClaims: []string{"2025 W1 Pat Ann 10 runner-up=Cat@6 overbid=4 bidders=2"},
		},
		{
			// Bob and Cat both bid 15: the runner-up is named by name order; 20 - 15 = 5.
			name:     "runners-up tied on bid are named in name order",
			managers: refs("Ann", "Bob", "Cat"),
			bids: []stats.WaiverBid{
				bid(2025, 1, "Ann", "Pat", 20, true),
				bid(2025, 1, "Cat", "Pat", 15, false),
				bid(2025, 1, "Bob", "Pat", 15, false),
			},
			wantManagers: []string{
				"Ann 1/1/0 spent=20 contested=1 overbid=5",
				"Bob 1/0/1 spent=0 contested=0 overbid=0",
				"Cat 1/0/1 spent=0 contested=0 overbid=0",
			},
			wantClaims: []string{"2025 W1 Pat Ann 20 runner-up=Bob@15 overbid=5 bidders=3"},
		},
		{
			// Ann: contested wins overbid 3 (Pat 13 - 10) and 5 (Quin 25 - 20) = 8;
			// the uncontested Ray claim adds to spent (13 + 25 + 7 = 45) but not to overbid.
			// Claims: season, then week, then winning bid high first.
			name:     "overbids add up over contested wins and claims are in season, week, bid order",
			managers: refs("Ann", "Bob"),
			bids: []stats.WaiverBid{
				bid(2026, 1, "Ann", "Ray", 7, true),
				bid(2025, 3, "Ann", "Pat", 13, true),
				bid(2025, 3, "Bob", "Pat", 10, false),
				bid(2025, 3, "Ann", "Quin", 25, true),
				bid(2025, 3, "Bob", "Quin", 20, false),
			},
			wantManagers: []string{
				"Ann 3/3/0 spent=45 contested=2 overbid=8",
				"Bob 2/0/2 spent=0 contested=0 overbid=0",
			},
			wantClaims: []string{
				"2025 W3 Quin Ann 25 runner-up=Bob@20 overbid=5 bidders=2",
				"2025 W3 Pat Ann 13 runner-up=Bob@10 overbid=3 bidders=2",
				"2026 W1 Ray Ann 7 runner-up=-@- overbid=- bidders=1",
			},
		},
		{
			// A bid from a manager missing from managers still gets a row.
			name:     "a bidder missing from the manager list still gets a row",
			managers: refs("Ann"),
			bids:     []stats.WaiverBid{bid(2025, 1, "Zoe", "Pat", 3, true)},
			wantManagers: []string{
				"Zoe 1/1/0 spent=3 contested=0 overbid=0",
				"Ann 0/0/0 spent=0 contested=0 overbid=0",
			},
			wantClaims: []string{"2025 W1 Pat Zoe 3 runner-up=-@- overbid=- bidders=1"},
		},
		// Bug 3: Sleeper's note says why a claim failed. Only an outbid claim (or one with
		// no note, like every fixture bid above) is a waiver lost or a runner-up; roster
		// and budget failures are FailedOther. The key's bids/won/lost leave them out
		// of "lost", so Bob below reads 1/0/0.
		{
			// Bob's 15 failed on roster size, not to Ann: uncontested, 1 bidder.
			name:     "a roster failure below the winning bid is not the runner-up",
			managers: refs("Ann", "Bob"),
			bids: []stats.WaiverBid{
				bid(2025, 1, "Ann", "Pat", 20, true),
				noted(bid(2025, 1, "Bob", "Pat", 15, false), noteRoster),
			},
			wantManagers: []string{
				"Ann 1/1/0 spent=20 contested=0 overbid=0",
				"Bob 1/0/0 spent=0 contested=0 overbid=0",
			},
			wantClaims:      []string{"2025 W1 Pat Ann 20 runner-up=-@- overbid=- bidders=1"},
			wantFailedOther: map[string]int{"Bob": 1},
		},
		{
			// Bob's 18 failed on roster size; Cat's 12 was outbid: runner-up Cat,
			// overbid 20 - 12 = 8, bidders Ann and Cat = 2.
			name:     "the runner-up is the highest outbid bid, skipping a roster failure",
			managers: refs("Ann", "Bob", "Cat"),
			bids: []stats.WaiverBid{
				bid(2025, 1, "Ann", "Pat", 20, true),
				noted(bid(2025, 1, "Bob", "Pat", 18, false), noteRoster),
				noted(bid(2025, 1, "Cat", "Pat", 12, false), noteOutbid),
			},
			wantManagers: []string{
				"Ann 1/1/0 spent=20 contested=1 overbid=8",
				"Bob 1/0/0 spent=0 contested=0 overbid=0",
				"Cat 1/0/1 spent=0 contested=0 overbid=0",
			},
			wantClaims:      []string{"2025 W1 Pat Ann 20 runner-up=Cat@12 overbid=8 bidders=2"},
			wantFailedOther: map[string]int{"Bob": 1},
		},
		{
			// The real outbid note: Bob's 22 lost to Ann's 30, overbid 8.
			name:     "a bid with the outbid note is a waiver lost and the runner-up",
			managers: refs("Ann", "Bob"),
			bids: []stats.WaiverBid{
				bid(2025, 2, "Ann", "Wade", 30, true),
				noted(bid(2025, 2, "Bob", "Wade", 22, false), noteOutbid),
			},
			wantManagers: []string{
				"Ann 1/1/0 spent=30 contested=1 overbid=8",
				"Bob 1/0/1 spent=0 contested=0 overbid=0",
			},
			wantClaims:      []string{"2025 W2 Wade Ann 30 runner-up=Bob@22 overbid=8 bidders=2"},
			wantFailedOther: map[string]int{},
		},
		{
			// Over budget and a locked drop are failures for another reason too.
			name:     "budget and locked-drop failures are FailedOther, not lost",
			managers: refs("Ann", "Bob", "Cat"),
			bids: []stats.WaiverBid{
				bid(2025, 1, "Ann", "Pat", 10, true),
				noted(bid(2025, 1, "Bob", "Pat", 9, false), noteBudget),
				noted(bid(2025, 1, "Cat", "Pat", 8, false), noteDrop),
			},
			wantManagers: []string{
				"Ann 1/1/0 spent=10 contested=0 overbid=0",
				"Bob 1/0/0 spent=0 contested=0 overbid=0",
				"Cat 1/0/0 spent=0 contested=0 overbid=0",
			},
			wantClaims:      []string{"2025 W1 Pat Ann 10 runner-up=-@- overbid=- bidders=1"},
			wantFailedOther: map[string]int{"Bob": 1, "Cat": 1},
		},
		{
			// Nobody won and nobody was outbid: no claim, no waivers lost.
			name:     "an auction where every bid failed on roster size lists no claim",
			managers: refs("Bob", "Cat"),
			bids: []stats.WaiverBid{
				noted(bid(2025, 1, "Bob", "Pat", 12, false), noteRoster),
				noted(bid(2025, 1, "Cat", "Pat", 10, false), noteRoster),
			},
			wantManagers: []string{
				"Bob 1/0/0 spent=0 contested=0 overbid=0",
				"Cat 1/0/0 spent=0 contested=0 overbid=0",
			},
			wantClaims:      []string{},
			wantFailedOther: map[string]int{"Bob": 1, "Cat": 1},
		},
		{
			// The real league's 2025 week 13 case: the same player claimed twice in one
			// week. Ann's 125 beat Cat's 50 (overbid 75, bidders 2). Bob's 1 beat nobody:
			// Cat's 50 is above it and Ann is another winner, so 1 bidder, uncontested.
			// Managers: 1 bid each, then spent 125, 1, 0.
			name:     "two winners in one week: each claim counts only the bids it beat",
			managers: refs("Ann", "Bob", "Cat"),
			bids: []stats.WaiverBid{
				bid(2025, 13, "Bob", "Pat", 1, true),
				bid(2025, 13, "Ann", "Pat", 125, true),
				noted(bid(2025, 13, "Cat", "Pat", 50, false), noteOutbid),
			},
			wantManagers: []string{
				"Ann 1/1/0 spent=125 contested=1 overbid=75",
				"Bob 1/1/0 spent=1 contested=0 overbid=0",
				"Cat 1/0/1 spent=0 contested=0 overbid=0",
			},
			wantClaims: []string{
				"2025 W13 Pat Ann 125 runner-up=Cat@50 overbid=75 bidders=2",
				"2025 W13 Pat Bob 1 runner-up=-@- overbid=- bidders=1",
			},
			wantFailedOther: map[string]int{},
		},
		{
			name:         "no bids gives a zero row per manager and no claims",
			managers:     refs("Bob", "Ann"),
			bids:         nil,
			wantManagers: []string{"Ann 0/0/0 spent=0 contested=0 overbid=0", "Bob 0/0/0 spent=0 contested=0 overbid=0"},
			wantClaims:   []string{},
		},
		{
			name:         "no managers and no bids is empty",
			managers:     nil,
			bids:         nil,
			wantManagers: []string{},
			wantClaims:   []string{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := stats.WaiverActivity(tt.managers, tt.bids)
			if tt.wantFailedOther != nil {
				for _, m := range got.Managers {
					if m.FailedOther != tt.wantFailedOther[m.Name] {
						t.Errorf("%s FailedOther = %d, want %d", m.Name, m.FailedOther, tt.wantFailedOther[m.Name])
					}
				}
			}
			if keys := waiverManagerKeys(got.Managers); !slices.Equal(keys, tt.wantManagers) {
				t.Errorf("managers =\n  %v\nwant\n  %v", keys, tt.wantManagers)
			}
			if keys := waiverClaimKeys(got.Claims); !slices.Equal(keys, tt.wantClaims) {
				t.Errorf("claims =\n  %v\nwant\n  %v", keys, tt.wantClaims)
			}
		})
	}
}

// The runner-up is identified by manager_id as well as name, so the tool can report it.
func TestWaiverActivityRunnerUpID(t *testing.T) {
	got := stats.WaiverActivity(refs("Dave", "Chris"), []stats.WaiverBid{
		bid(2025, 2, "Dave", "Wade", 30, true),
		bid(2025, 2, "Chris", "Wade", 22, false),
	})
	if len(got.Claims) != 1 {
		t.Fatalf("len(claims) = %d, want 1", len(got.Claims))
	}
	c := got.Claims[0]
	if c.ManagerID != "mgr_dave" || c.RunnerUpID != "mgr_chris" || c.PlayerID != "p_wade" {
		t.Errorf("claim ids = winner %q, runner-up %q, player %q; want mgr_dave, mgr_chris, p_wade",
			c.ManagerID, c.RunnerUpID, c.PlayerID)
	}
}
