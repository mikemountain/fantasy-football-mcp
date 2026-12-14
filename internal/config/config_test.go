package config

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadRepoDefaultConfig(t *testing.T) {
	repoConfigPath := filepath.Join("..", "..", "config", "league.json")
	cfg, err := LoadFile(repoConfigPath)
	if err != nil {
		t.Fatalf("LoadFile(%q) returned error: %v", repoConfigPath, err)
	}

	if cfg.RootLeagueID != "1389739526129213440" {
		t.Errorf("RootLeagueID = %q, want %q", cfg.RootLeagueID, "1389739526129213440")
	}
	if len(cfg.SupplementalLeagueIDs) != 1 || cfg.SupplementalLeagueIDs[0] != "598916196800196608" {
		t.Errorf("SupplementalLeagueIDs = %v, want [598916196800196608]", cfg.SupplementalLeagueIDs)
	}
	if got := cfg.ManagerAliases["598944073444806656"]; got != "449340099428085760" {
		t.Errorf("ManagerAliases[598944073444806656] = %q, want %q", got, "449340099428085760")
	}
	if cfg.DBPath != "data/league.db" {
		t.Errorf("DBPath = %q, want %q", cfg.DBPath, "data/league.db")
	}

	if got := cfg.CanonicalManagerID("598944073444806656"); got != "449340099428085760" {
		t.Errorf("CanonicalManagerID(alias) = %q, want %q", got, "449340099428085760")
	}
	if got := cfg.CanonicalManagerID("999999"); got != "999999" {
		t.Errorf("CanonicalManagerID(unaliased) = %q, want %q", got, "999999")
	}
	if got := cfg.ResolveTeamName("720676143149195264", 1, "raw"); got != "Mike's 2021 Squad" {
		t.Errorf("ResolveTeamName(overridden) = %q, want %q", got, "Mike's 2021 Squad")
	}
	if got := cfg.ResolveTeamName("720676143149195264", 99, "Original Name"); got != "Original Name" {
		t.Errorf("ResolveTeamName(unoverridden) = %q, want %q", got, "Original Name")
	}
}

func TestLoadOverridesPrecedence(t *testing.T) {
	tmpDir := t.TempDir()

	envConfigPath := filepath.Join(tmpDir, "env_league.json")
	flagConfigPath := filepath.Join(tmpDir, "flag_league.json")

	writeTestFile(t, envConfigPath, `{
		"root_league_id": "111",
		"supplemental_league_ids": [],
		"manager_aliases": {},
		"db_path": "data/from_env_config.db"
	}`)
	writeTestFile(t, flagConfigPath, `{
		"root_league_id": "222",
		"supplemental_league_ids": ["333"],
		"manager_aliases": {"a": "b"},
		"db_path": "data/from_flag_config.db"
	}`)

	// 1. Env vars override default config path and JSON db_path.
	t.Setenv(EnvConfigPath, envConfigPath)
	t.Setenv(EnvDBPath, "data/from_env_var.db")

	cfg, err := Load(Overrides{})
	if err != nil {
		t.Fatalf("Load with env overrides failed: %v", err)
	}
	if cfg.RootLeagueID != "111" {
		t.Errorf("RootLeagueID = %q, want %q", cfg.RootLeagueID, "111")
	}
	if cfg.DBPath != "data/from_env_var.db" {
		t.Errorf("DBPath = %q, want %q", cfg.DBPath, "data/from_env_var.db")
	}

	// 2. CLI flags override env vars and JSON values.
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	var overrides Overrides
	BindFlags(fs, &overrides)
	if err := fs.Parse([]string{"-config", flagConfigPath, "-db", "data/from_flag.db"}); err != nil {
		t.Fatalf("fs.Parse failed: %v", err)
	}

	cfg, err = Load(overrides)
	if err != nil {
		t.Fatalf("Load with flag overrides failed: %v", err)
	}
	if cfg.RootLeagueID != "222" {
		t.Errorf("RootLeagueID = %q, want %q", cfg.RootLeagueID, "222")
	}
	if cfg.DBPath != "data/from_flag.db" {
		t.Errorf("DBPath = %q, want %q", cfg.DBPath, "data/from_flag.db")
	}
}

func TestLoadDBOverrideSatisfiesMissingJSONDBPath(t *testing.T) {
	tmpDir := t.TempDir()
	cfgPath := filepath.Join(tmpDir, "no_db.json")
	writeTestFile(t, cfgPath, `{"root_league_id": "12345"}`)

	t.Setenv(EnvConfigPath, "")
	t.Setenv(EnvDBPath, "")

	if _, err := Load(Overrides{ConfigPath: cfgPath}); err == nil {
		t.Fatal("expected error when db_path is missing and no override is provided")
	}

	cfg, err := Load(Overrides{ConfigPath: cfgPath, DBPath: filepath.Join(tmpDir, "override.db")})
	if err != nil {
		t.Fatalf("expected override db_path to satisfy validation, got error: %v", err)
	}
	if cfg.SupplementalLeagueIDs == nil {
		t.Error("expected SupplementalLeagueIDs to be initialized non-nil")
	}
	if cfg.ManagerAliases == nil {
		t.Error("expected ManagerAliases to be initialized non-nil")
	}
}

func TestValidationErrors(t *testing.T) {
	tests := []struct {
		name    string
		json    string
		wantErr string
	}{
		{
			name:    "missing root_league_id",
			json:    `{"db_path": "data/league.db"}`,
			wantErr: "root_league_id is required",
		},
		{
			name:    "missing db_path",
			json:    `{"root_league_id": "123"}`,
			wantErr: "db_path is required",
		},
		{
			name:    "empty supplemental league id",
			json:    `{"root_league_id": "123", "supplemental_league_ids": [""], "db_path": "data/league.db"}`,
			wantErr: "must not be empty",
		},
		{
			name:    "duplicate supplemental league id",
			json:    `{"root_league_id": "123", "supplemental_league_ids": ["456", "456"], "db_path": "data/league.db"}`,
			wantErr: "duplicate league id",
		},
		{
			name:    "supplemental duplicates root",
			json:    `{"root_league_id": "123", "supplemental_league_ids": ["123"], "db_path": "data/league.db"}`,
			wantErr: "duplicates root_league_id",
		},
		{
			name:    "empty alias key",
			json:    `{"root_league_id": "123", "manager_aliases": {"": "456"}, "db_path": "data/league.db"}`,
			wantErr: "empty alias key",
		},
		{
			name:    "empty canonical user id",
			json:    `{"root_league_id": "123", "manager_aliases": {"456": "   "}, "db_path": "data/league.db"}`,
			wantErr: "empty canonical user_id",
		},
		{
			name:    "self alias",
			json:    `{"root_league_id": "123", "manager_aliases": {"456": "456"}, "db_path": "data/league.db"}`,
			wantErr: "cannot map to itself",
		},
		{
			name:    "chained alias",
			json:    `{"root_league_id": "123", "manager_aliases": {"a": "b", "b": "c"}, "db_path": "data/league.db"}`,
			wantErr: "itself an alias",
		},
		{
			name:    "unknown field",
			json:    `{"root_league_id": "123", "db_path": "data/league.db", "extra_field": true}`,
			wantErr: "unknown field",
		},
		{
			name:    "malformed team_name_overrides key",
			json:    `{"root_league_id": "123", "team_name_overrides": {"badkey": "Clean"}, "db_path": "data/league.db"}`,
			wantErr: "<league_id>:<roster_id>",
		},
		{
			name:    "invalid roster_id in team_name_overrides",
			json:    `{"root_league_id": "123", "team_name_overrides": {"123:0": "Clean"}, "db_path": "data/league.db"}`,
			wantErr: "invalid roster_id",
		},
		{
			name:    "empty value in team_name_overrides",
			json:    `{"root_league_id": "123", "team_name_overrides": {"123:1": "   "}, "db_path": "data/league.db"}`,
			wantErr: "must not be empty",
		},
	}

	tmpDir := t.TempDir()
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(tmpDir, strings.ReplaceAll(tc.name, " ", "_")+".json")
			writeTestFile(t, path, tc.json)

			_, err := LoadFile(path)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("error = %q, want substring %q", err.Error(), tc.wantErr)
			}
		})
	}
}

func TestLoadFileMissingPath(t *testing.T) {
	if _, err := LoadFile(""); err == nil {
		t.Fatal("expected error for empty path")
	}
	if _, err := LoadFile(filepath.Join(t.TempDir(), "does_not_exist.json")); err == nil {
		t.Fatal("expected error for missing file")
	}
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile(%q): %v", path, err)
	}
}
