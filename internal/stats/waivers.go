package stats

import (
	"cmp"
	"slices"
	"strings"
)

// WaiverBid is one FAAB waiver claim: a manager's bid on one player in one week.
type WaiverBid struct {
	TransactionID string
	Season        int
	Week          int
	ManagerID     string
	Manager       string
	PlayerID      string
	Player        string
	Bid           int
	Won           bool   // the claim's status is complete; any other status failed
	Notes         string // Sleeper's note on the claim; for a failed claim, why it failed
}

// WaiverFailure is why a failed waiver claim failed, as far as waiver stats care.
type WaiverFailure int

const (
	// WaiverFailureLost: outbid by another owner, or no reason recorded.
	WaiverFailureLost WaiverFailure = iota + 1
	// WaiverFailureOther: roster full, over budget, a locked drop, or any note not recognised.
	WaiverFailureOther
)

// noteOutbid is the part of Sleeper's failure note that means another owner won the player.
const noteOutbid = "claimed by another owner"

// ClassifyWaiverFailure reads Sleeper's note on a failed claim. No note, or a note
// saying another owner claimed the player, is a waiver lost; any other note
// (roster full, over budget, a locked drop, or a message not recognised) is not.
func ClassifyWaiverFailure(notes string) WaiverFailure {
	n := strings.ToLower(strings.TrimSpace(notes))
	if n == "" || strings.Contains(n, noteOutbid) {
		return WaiverFailureLost
	}
	return WaiverFailureOther
}

// outbid reports whether b is a failed claim that lost to another owner.
func outbid(b WaiverBid) bool {
	return !b.Won && ClassifyWaiverFailure(b.Notes) == WaiverFailureLost
}

// ManagerRef names a manager who appears in the summary even with no bids.
type ManagerRef struct {
	ManagerID string
	Name      string
}

// ManagerWaivers is one manager's waiver activity.
type ManagerWaivers struct {
	ManagerID     string
	Name          string
	BidsPlaced    int // WaiversWon + WaiversLost + FailedOther
	WaiversWon    int
	WaiversLost   int // failed claims outbid by another owner (or with no reason recorded)
	FailedOther   int // failed claims for another reason: roster full, over budget, ...
	FAABSpent     int // sum of winning bids
	ContestedWins int // wins with a runner-up
	OverbidTotal  int // sum of Overbid over contested wins
}

// WaiverClaim is one won waiver auction: every bid on one player in one season and week.
type WaiverClaim struct {
	Season      int
	Week        int
	PlayerID    string
	Player      string
	ManagerID   string
	Manager     string
	Bid         int
	RunnerUpID  string // empty when uncontested
	RunnerUp    string
	RunnerUpBid *int // nil when uncontested
	Overbid     *int // Bid - RunnerUpBid; nil when uncontested
	Bidders     int
}

// WaiverSummary is the result of WaiverActivity.
type WaiverSummary struct {
	Managers []ManagerWaivers
	Claims   []WaiverClaim
}

// auctionKey identifies one waiver auction: every bid on one player in one season and week.
type auctionKey struct {
	season, week int
	playerID     string
}

// WaiverActivity summarises waiver bids per manager and per won auction.
//
// Every manager in managers gets a row, and so does any other bidder with a
// manager_id. Managers are sorted by bids placed, then FAAB spent (both high
// first), then name. A failed bid is a waiver lost only when it lost to another
// owner (or has no note); otherwise it is FailedOther. Each won bid is a claim;
// its bidders are the winner plus the bids it beat (outbid, not above the winning
// bid), and its runner-up is the highest of those, with ties named in name order.
// Claims are sorted by season, week, winning bid (high first), then player.
func WaiverActivity(managers []ManagerRef, bids []WaiverBid) WaiverSummary {
	rows := make(map[string]*ManagerWaivers, len(managers))
	order := make([]string, 0, len(managers))
	row := func(id, name string) *ManagerWaivers {
		if r, ok := rows[id]; ok {
			return r
		}
		r := &ManagerWaivers{ManagerID: id, Name: name}
		rows[id] = r
		order = append(order, id)
		return r
	}
	for _, m := range managers {
		row(m.ManagerID, m.Name)
	}

	auctions := make(map[auctionKey][]WaiverBid)
	for _, b := range bids {
		k := auctionKey{b.Season, b.Week, b.PlayerID}
		auctions[k] = append(auctions[k], b)
		if b.ManagerID == "" {
			continue
		}
		r := row(b.ManagerID, b.Manager)
		r.BidsPlaced++
		switch {
		case b.Won:
			r.WaiversWon++
			r.FAABSpent += b.Bid
		case outbid(b):
			r.WaiversLost++
		default:
			r.FailedOther++
		}
	}

	claims := make([]WaiverClaim, 0)
	for _, auction := range auctions {
		for _, win := range auction {
			if !win.Won {
				continue
			}
			c := WaiverClaim{
				Season: win.Season, Week: win.Week,
				PlayerID: win.PlayerID, Player: win.Player,
				ManagerID: win.ManagerID, Manager: win.Manager,
				Bid: win.Bid, Bidders: 1 + len(beaten(auction, win.Bid)),
			}
			if ru, ok := runnerUp(auction, win.Bid); ok {
				bid, overbid := ru.Bid, win.Bid-ru.Bid
				c.RunnerUpID, c.RunnerUp = ru.ManagerID, ru.Manager
				c.RunnerUpBid, c.Overbid = &bid, &overbid
				if r, ok := rows[win.ManagerID]; ok {
					r.ContestedWins++
					r.OverbidTotal += overbid
				}
			}
			claims = append(claims, c)
		}
	}
	slices.SortFunc(claims, func(a, b WaiverClaim) int {
		return cmp.Or(
			cmp.Compare(a.Season, b.Season),
			cmp.Compare(a.Week, b.Week),
			cmp.Compare(b.Bid, a.Bid),
			strings.Compare(a.Player, b.Player),
			strings.Compare(a.PlayerID, b.PlayerID),
			strings.Compare(a.Manager, b.Manager),
		)
	})

	out := make([]ManagerWaivers, 0, len(order))
	for _, id := range order {
		out = append(out, *rows[id])
	}
	slices.SortFunc(out, func(a, b ManagerWaivers) int {
		return cmp.Or(
			cmp.Compare(b.BidsPlaced, a.BidsPlaced),
			cmp.Compare(b.FAABSpent, a.FAABSpent),
			strings.Compare(a.Name, b.Name),
			strings.Compare(a.ManagerID, b.ManagerID),
		)
	})
	return WaiverSummary{Managers: out, Claims: claims}
}

// beaten returns the bids in auction that a winning bid of winningBid beat: claims
// that lost to another owner and are not above it. Other winners, bids that failed
// for another reason (roster, budget) and higher failed bids are not beaten by it.
func beaten(auction []WaiverBid, winningBid int) []WaiverBid {
	var out []WaiverBid
	for _, b := range auction {
		if outbid(b) && b.Bid <= winningBid {
			out = append(out, b)
		}
	}
	return out
}

// runnerUp returns the highest bid a winning bid of winningBid beat, taking the
// earlier name (then manager_id) on a tied bid.
func runnerUp(auction []WaiverBid, winningBid int) (WaiverBid, bool) {
	var best WaiverBid
	found := false
	for _, b := range beaten(auction, winningBid) {
		if !found || b.Bid > best.Bid ||
			(b.Bid == best.Bid && cmp.Or(strings.Compare(b.Manager, best.Manager), strings.Compare(b.ManagerID, best.ManagerID)) < 0) {
			best, found = b, true
		}
	}
	return best, found
}
