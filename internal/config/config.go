package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

const (
	DefaultConfigPath = "config/league.json"
	DefaultDBPath     = "data/league.db"

	EnvConfigPath = "FFMCP_CONFIG"
	EnvDBPath     = "FFMCP_DB_PATH"
)

// Config holds declarative league and storage settings loaded from config/league.json.
type Config struct {
	RootLeagueID          string            `json:"root_league_id"`
	SupplementalLeagueIDs []string          `json:"supplemental_league_ids"`
	ManagerAliases        map[string]string `json:"manager_aliases"`
	DBPath                string            `json:"db_path"`
}

// Overrides allows callers (CLI flags, tests, etc.) to override config and DB paths.
type Overrides struct {
	ConfigPath string
	DBPath     string
}

// BindFlags registers standard -config and -db flags on the provided FlagSet.
func BindFlags(fs *flag.FlagSet, o *Overrides) {
	fs.StringVar(&o.ConfigPath, "config", "", fmt.Sprintf("path to league config JSON (env: %s, default: %s)", EnvConfigPath, DefaultConfigPath))
	fs.StringVar(&o.DBPath, "db", "", fmt.Sprintf("path to SQLite database file (env: %s, overrides config db_path)", EnvDBPath))
}

// ResolveConfigPath resolves the config file path using precedence:
// explicit override (flag) > FFMCP_CONFIG env var > DefaultConfigPath.
func ResolveConfigPath(override string) string {
	if v := strings.TrimSpace(override); v != "" {
		return v
	}
	if v := strings.TrimSpace(os.Getenv(EnvConfigPath)); v != "" {
		return v
	}
	return DefaultConfigPath
}

// Load reads the league configuration JSON, applies environment and flag overrides,
// and validates the resulting configuration.
//
// Precedence:
//   - Config path: Overrides.ConfigPath > FFMCP_CONFIG > DefaultConfigPath
//   - DB path:     Overrides.DBPath > FFMCP_DB_PATH > JSON db_path
func Load(overrides Overrides) (*Config, error) {
	configPath := ResolveConfigPath(overrides.ConfigPath)

	cfg, err := loadRawFile(configPath)
	if err != nil {
		return nil, err
	}

	if envDB := strings.TrimSpace(os.Getenv(EnvDBPath)); envDB != "" {
		cfg.DBPath = envDB
	}
	if flagDB := strings.TrimSpace(overrides.DBPath); flagDB != "" {
		cfg.DBPath = flagDB
	}

	cfg.normalize()

	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("invalid config %q: %w", configPath, err)
	}

	return cfg, nil
}

// LoadFile reads and validates a league configuration file directly without applying
// environment variable or flag overrides.
func LoadFile(path string) (*Config, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("config path is required")
	}

	cfg, err := loadRawFile(path)
	if err != nil {
		return nil, err
	}

	cfg.normalize()

	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("invalid config %q: %w", path, err)
	}

	return cfg, nil
}

func loadRawFile(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %q: %w", path, err)
	}

	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()

	var cfg Config
	if err := dec.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("parse config %q: %w", path, err)
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return nil, fmt.Errorf("parse config %q: unexpected trailing data", path)
	}

	return &cfg, nil
}

func (c *Config) normalize() {
	c.RootLeagueID = strings.TrimSpace(c.RootLeagueID)
	c.DBPath = strings.TrimSpace(c.DBPath)

	if c.SupplementalLeagueIDs == nil {
		c.SupplementalLeagueIDs = []string{}
	} else {
		for i, id := range c.SupplementalLeagueIDs {
			c.SupplementalLeagueIDs[i] = strings.TrimSpace(id)
		}
	}

	if c.ManagerAliases == nil {
		c.ManagerAliases = map[string]string{}
	} else {
		normalized := make(map[string]string, len(c.ManagerAliases))
		for k, v := range c.ManagerAliases {
			normalized[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
		c.ManagerAliases = normalized
	}
}

// Validate checks that all required fields are present and internally consistent.
func (c *Config) Validate() error {
	if c == nil {
		return errors.New("config is nil")
	}

	if strings.TrimSpace(c.RootLeagueID) == "" {
		return errors.New("root_league_id is required")
	}

	if strings.TrimSpace(c.DBPath) == "" {
		return errors.New("db_path is required")
	}

	seenSupplemental := make(map[string]struct{}, len(c.SupplementalLeagueIDs))
	for i, rawID := range c.SupplementalLeagueIDs {
		id := strings.TrimSpace(rawID)
		if id == "" {
			return fmt.Errorf("supplemental_league_ids[%d] must not be empty", i)
		}
		if id == strings.TrimSpace(c.RootLeagueID) {
			return fmt.Errorf("supplemental_league_ids[%d] duplicates root_league_id %q", i, id)
		}
		if _, dup := seenSupplemental[id]; dup {
			return fmt.Errorf("supplemental_league_ids contains duplicate league id %q", id)
		}
		seenSupplemental[id] = struct{}{}
	}

	for rawAlias, rawCanonical := range c.ManagerAliases {
		alias := strings.TrimSpace(rawAlias)
		canonical := strings.TrimSpace(rawCanonical)
		if alias == "" {
			return errors.New("manager_aliases contains an empty alias key")
		}
		if canonical == "" {
			return fmt.Errorf("manager_aliases[%q] has an empty canonical user_id", alias)
		}
		if alias == canonical {
			return fmt.Errorf("manager_aliases[%q] cannot map to itself", alias)
		}
	}

	for rawAlias, rawCanonical := range c.ManagerAliases {
		alias := strings.TrimSpace(rawAlias)
		canonical := strings.TrimSpace(rawCanonical)
		if _, isChained := c.ManagerAliases[canonical]; isChained {
			return fmt.Errorf("manager_aliases[%q] maps to %q, which is itself an alias", alias, canonical)
		}
	}

	return nil
}

// CanonicalManagerID resolves a Sleeper user_id through manager_aliases.
// If no alias exists, it returns userID unchanged.
func (c *Config) CanonicalManagerID(userID string) string {
	if c == nil {
		return userID
	}
	if canonical, ok := c.ManagerAliases[userID]; ok {
		return canonical
	}
	return userID
}
