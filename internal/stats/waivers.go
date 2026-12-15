package stats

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
	Won           bool // the claim's status is complete; any other status lost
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
	BidsPlaced    int // WaiversWon + WaiversLost
	WaiversWon    int
	WaiversLost   int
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

// WaiverActivity summarises waiver bids per manager and per won auction. Not implemented yet ([red]).
func WaiverActivity(managers []ManagerRef, bids []WaiverBid) WaiverSummary {
	return WaiverSummary{}
}
