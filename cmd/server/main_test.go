package main

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"ffmcp/internal/db"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const testTimeout = 2 * time.Second

// makeDB creates an empty SQLite file at path (parent dirs included) and closes it.
// Ticket 0 runs no queries, so the file needs no schema.
func makeDB(t *testing.T, path string) {
	t.Helper()
	conn, err := db.Open(t.Context(), path)
	if err != nil {
		t.Fatalf("create test db %q: %v", path, err)
	}
	if err := conn.Close(); err != nil {
		t.Fatalf("close test db %q: %v", path, err)
	}
}

// startServer runs run() on one end of an in-memory transport pair and connects
// a client to the other. It returns the client session and a stop function that
// cancels the server and returns run's error.
func startServer(t *testing.T, args []string, exeDir string) (*mcp.ClientSession, func() error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), testTimeout)
	serverT, clientT := mcp.NewInMemoryTransports()

	errc := make(chan error, 1)
	go func() { errc <- run(ctx, args, exeDir, serverT) }()

	// Connect in its own goroutine: if run exits early nothing reads the other end
	// of the in-memory pipe, and Connect would block forever instead of failing.
	type connectResult struct {
		cs  *mcp.ClientSession
		err error
	}
	connc := make(chan connectResult, 1)
	go func() {
		client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0"}, nil)
		cs, err := client.Connect(ctx, clientT, nil)
		connc <- connectResult{cs, err}
	}()

	var cs *mcp.ClientSession
	select {
	case r := <-connc:
		if r.err != nil {
			cancel()
			t.Fatalf("client connect: %v", r.err)
		}
		cs = r.cs
	case runErr := <-errc:
		cancel()
		t.Fatalf("run returned before the client connected: %v", runErr)
	case <-time.After(testTimeout):
		cancel()
		t.Fatal("client did not connect within 2s")
	}

	stop := func() error {
		_ = cs.Close()
		cancel()
		select {
		case err := <-errc:
			return err
		case <-time.After(testTimeout):
			t.Fatal("run did not return within 2s of cancel")
			return nil
		}
	}
	return cs, stop
}

// runExpectingError calls run with args and requires it to return an error
// before any client connects.
func runExpectingError(t *testing.T, args []string, exeDir string) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), testTimeout)
	defer cancel()
	serverT, _ := mcp.NewInMemoryTransports()

	err := run(ctx, args, exeDir, serverT)
	if err == nil {
		t.Fatalf("run(%q) returned nil, want an error", args)
	}
	return err
}

// Connect through in-memory transports, initialize, and list the registered tools.
// Ticket 0 asserted 0 tools; ticket 2 registers resolve_manager; ticket 3 query_game_splits;
// ticket 4 get_head_to_head; ticket 5 get_leaderboard.
// The constitution path points at a file that doesn't exist: the server must still start.
func TestRunServesEmptyServer(t *testing.T) {
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "league.db")
	makeDB(t, dbPath)

	cs, stop := startServer(t, []string{
		"-db", dbPath,
		"-constitution", filepath.Join(tmp, "missing.docx"),
	}, t.TempDir())

	if got := cs.InitializeResult().ServerInfo.Name; got != "ffmcp" {
		t.Errorf("server name = %q, want %q", got, "ffmcp")
	}

	res, err := cs.ListTools(t.Context(), &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
	}
	slices.Sort(names)
	if want := []string{"get_head_to_head", "get_leaderboard", "query_game_splits", "resolve_manager"}; !slices.Equal(names, want) {
		t.Errorf("ListTools returned %v, want %v", names, want)
	}

	if err := stop(); err != nil {
		t.Errorf("run returned %v after cancel, want nil", err)
	}
}

// A relative -db resolves against the executable's directory, not the working
// directory. The working directory here is cmd/server, which has no data/league.db.
func TestRunResolvesRelativeDBAgainstExeDir(t *testing.T) {
	exeDir := t.TempDir()
	makeDB(t, filepath.Join(exeDir, "data", "league.db"))

	cs, stop := startServer(t, []string{"-db", filepath.Join("data", "league.db")}, exeDir)

	if got := cs.InitializeResult().ServerInfo.Name; got != "ffmcp" {
		t.Errorf("server name = %q, want %q", got, "ffmcp")
	}
	if err := stop(); err != nil {
		t.Errorf("run returned %v after cancel, want nil", err)
	}
}

// Acceptance: a missing -db file fails at startup with an error naming the resolved path,
// and the read-only open never creates the file.
func TestRunMissingDBNamesResolvedPath(t *testing.T) {
	exeDir := t.TempDir()
	want := filepath.Join(exeDir, "data", "nope.db")

	err := runExpectingError(t, []string{"-db", filepath.Join("data", "nope.db")}, exeDir)

	if !strings.Contains(err.Error(), want) {
		t.Errorf("error %q does not name the resolved path %q", err, want)
	}
	if _, statErr := os.Stat(want); !errors.Is(statErr, fs.ErrNotExist) {
		t.Errorf("os.Stat(%q) = %v, want not-exist (run must not create the db)", want, statErr)
	}
}

func TestRunRequiresDBFlag(t *testing.T) {
	err := runExpectingError(t, nil, t.TempDir())

	if !strings.Contains(err.Error(), "-db is required") {
		t.Errorf("error = %q, want it to contain %q", err, "-db is required")
	}
}

func TestRunUnknownFlagFails(t *testing.T) {
	err := runExpectingError(t, []string{"-bogus"}, t.TempDir())

	if !strings.Contains(err.Error(), "bogus") {
		t.Errorf("error = %q, want it to mention the unknown flag %q", err, "bogus")
	}
}
