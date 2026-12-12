package verify

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"ffmcp/internal/config"
)

// Verifier audits the normalized Silver SQLite database against both Sleeper's
// Bronze raw payloads (raw_sleeper_payloads) and league domain invariants.
type Verifier struct {
	db   *sql.DB
	cfg  *config.Config
	opts Options
	now  func() time.Time
}

// Option configures a Verifier.
type Option func(*Verifier)

// WithOptions overrides the default verification options.
func WithOptions(opts Options) Option {
	return func(v *Verifier) {
		v.opts = opts
	}
}

// New creates a new Verifier backed by db and cfg.
func New(db *sql.DB, cfg *config.Config, opts ...Option) (*Verifier, error) {
	if db == nil {
		return nil, errors.New("database connection is required")
	}
	if cfg == nil {
		cfg = &config.Config{ManagerAliases: map[string]string{}}
	}

	v := &Verifier{
		db:   db,
		cfg:  cfg,
		opts: DefaultOptions(),
		now:  func() time.Time { return time.Now().UTC() },
	}
	for _, opt := range opts {
		if opt != nil {
			opt(v)
		}
	}
	return v, nil
}

// VerifyAll runs every verification check and returns a structured Report.
func (v *Verifier) VerifyAll(ctx context.Context) (*Report, error) {
	started := v.now()
	rep := &Report{
		Status: StatusPass,
	}

	checks := []func(context.Context) (CheckResult, error){
		v.checkSeasonCoverage,
		v.checkIdentityContinuity,
		v.checkRegularSeasonReconciliation,
		v.checkPlayoffBracketReconciliation,
		v.checkDraftAndKeeperSanity,
		v.checkTransactionsAndPlayers,
		v.checkOptimalLineupSanity,
	}

	for _, fn := range checks {
		res, err := fn(ctx)
		if err != nil {
			return rep, fmt.Errorf("verify check failed unexpectedly: %w", err)
		}
		rep.Checks = append(rep.Checks, res)
		switch res.Status {
		case StatusFail:
			rep.FailCount++
		case StatusWarn:
			rep.WarnCount++
		default:
			rep.PassCount++
		}
		if res.Status.Severity() > rep.Status.Severity() {
			rep.Status = res.Status
		}
	}

	rep.Duration = v.now().Sub(started)
	if rep.Duration < 0 {
		rep.Duration = 0
	}
	return rep, nil
}
