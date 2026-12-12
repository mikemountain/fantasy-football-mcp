package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseArgsModesAndValidation(t *testing.T) {
	tests := []struct {
		name        string
		args        []string
		wantErr     bool
		wantFull    bool
		wantCurrent bool
		wantRebuild bool
		wantForce   bool
		wantVerify  bool
	}{
		{
			name:        "rebuild and verify flags",
			args:        []string{"--config", "config/league.json", "--rebuild", "--verify"},
			wantRebuild: true,
			wantVerify:  true,
		},
		{
			name:     "full flag",
			args:     []string{"--full"},
			wantFull: true,
		},
		{
			name:        "current flag",
			args:        []string{"--current"},
			wantCurrent: true,
		},
		{
			name:      "force alone implies full",
			args:      []string{"--force"},
			wantFull:  true,
			wantForce: true,
		},
		{
			name:        "current with force",
			args:        []string{"--current", "--force"},
			wantCurrent: true,
			wantForce:   true,
		},
		{
			name:       "verify only",
			args:       []string{"--verify"},
			wantVerify: true,
		},
		{
			name:        "subcommand rebuild with verify",
			args:        []string{"rebuild", "--verify"},
			wantRebuild: true,
			wantVerify:  true,
		},
		{
			name:    "no action errors",
			args:    []string{"--config", "config/league.json"},
			wantErr: true,
		},
		{
			name:    "mutually exclusive full and current",
			args:    []string{"--full", "--current"},
			wantErr: true,
		},
		{
			name:    "mutually exclusive full and rebuild",
			args:    []string{"--full", "--rebuild"},
			wantErr: true,
		},
		{
			name:    "force with rebuild rejected",
			args:    []string{"--rebuild", "--force"},
			wantErr: true,
		},
		{
			name:    "unknown subcommand rejected",
			args:    []string{"bogus"},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var stderr bytes.Buffer
			got, err := parseArgs(tc.args, &stderr)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for args %v, got nil (%+v)", tc.args, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for args %v: %v", tc.args, err)
			}
			if got.full != tc.wantFull || got.current != tc.wantCurrent || got.rebuild != tc.wantRebuild || got.force != tc.wantForce || got.verify != tc.wantVerify {
				t.Fatalf("got %+v, want full=%v current=%v rebuild=%v force=%v verify=%v",
					got, tc.wantFull, tc.wantCurrent, tc.wantRebuild, tc.wantForce, tc.wantVerify)
			}
		})
	}
}

func TestRunVerifyFailsOnEmptyDB(t *testing.T) {
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "empty.db")
	cfgPath := filepath.Join(tmp, "league.json")
	cfgJSON := `{"root_league_id":"1389739526129213440","supplemental_league_ids":["598916196800196608"],"manager_aliases":{},"db_path":"` + filepath.ToSlash(dbPath) + `"}`
	if err := os.WriteFile(cfgPath, []byte(cfgJSON), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	var stdout, stderr bytes.Buffer
	err := run([]string{"--config", cfgPath, "--verify"}, &stdout, &stderr)
	if err == nil {
		t.Fatal("expected verification failure on empty DB, got nil")
	}
	if !strings.Contains(err.Error(), "verification failed") {
		t.Fatalf("expected verification failed error, got: %v", err)
	}
}
