package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"ffmcp/internal/db"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const testTimeout = 2 * time.Second

// makeDB creates a SQLite file at path (parent dirs included) with every migration
// applied, then closes it. The tables are empty: startup only checks that the schema
// is there, and the tool-list tests call no tools.
func makeDB(t *testing.T, path string) {
	t.Helper()
	conn, err := db.Open(t.Context(), path)
	if err != nil {
		t.Fatalf("create test db %q: %v", path, err)
	}
	if err := db.Migrate(t.Context(), conn); err != nil {
		_ = conn.Close()
		t.Fatalf("migrate test db %q: %v", path, err)
	}
	if err := conn.Close(); err != nil {
		t.Fatalf("close test db %q: %v", path, err)
	}
}

// syncBuffer is a bytes.Buffer that is safe to write from run's goroutine.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// startServer runs run() on one end of an in-memory transport pair and connects
// a client to the other. It returns the client session and a stop function that
// cancels the server and returns run's error. stop also runs at cleanup, so a
// test that fails before calling it still shuts the server down.
//
// The server's context has no deadline: a deadline would make run return
// context.DeadlineExceeded on a slow machine. Only the waits below are bounded.
func startServer(t *testing.T, args []string, exeDir string, stderr io.Writer) (*mcp.ClientSession, func() error) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	serverT, clientT := mcp.NewInMemoryTransports()

	errc := make(chan error, 1)
	go func() { errc <- run(ctx, args, exeDir, stderr, serverT) }()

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

	var once sync.Once
	var runErr error
	stop := func() error {
		once.Do(func() {
			_ = cs.Close()
			cancel()
			select {
			case runErr = <-errc:
			case <-time.After(testTimeout):
				runErr = errors.New("run did not return within 2s of cancel")
			}
		})
		return runErr
	}
	t.Cleanup(func() { _ = stop() })
	return cs, stop
}

// runExpectingError calls run with args and requires it to return an error
// before any client connects.
func runExpectingError(t *testing.T, args []string, exeDir string) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), testTimeout)
	defer cancel()
	serverT, _ := mcp.NewInMemoryTransports()

	err := run(ctx, args, exeDir, io.Discard, serverT)
	if err == nil {
		t.Fatalf("run(%q) returned nil, want an error", args)
	}
	return err
}

// Connect through in-memory transports, initialize, and list the registered tools.
// Ticket 0 asserted 0 tools; ticket 2 registers resolve_manager; ticket 3 query_game_splits;
// ticket 4 get_head_to_head; ticket 5 get_leaderboard; S1 get_keeper_history; S2 get_waiver_activity;
// S4 get_draft_report.
// The constitution path points at a file that doesn't exist: the server must still start.
func TestRunServesRegisteredTools(t *testing.T) {
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "league.db")
	makeDB(t, dbPath)

	cs, stop := startServer(t, []string{
		"-db", dbPath,
		"-constitution", filepath.Join(tmp, "missing.docx"),
	}, t.TempDir(), io.Discard)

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
	if want := []string{"get_draft_report", "get_head_to_head", "get_keeper_history", "get_leaderboard", "get_waiver_activity", "query_game_splits", "resolve_manager"}; !slices.Equal(names, want) {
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

	cs, stop := startServer(t, []string{"-db", filepath.Join("data", "league.db")}, exeDir, io.Discard)

	if got := cs.InitializeResult().ServerInfo.Name; got != "ffmcp" {
		t.Errorf("server name = %q, want %q", got, "ffmcp")
	}
	if err := stop(); err != nil {
		t.Errorf("run returned %v after cancel, want nil", err)
	}
}

// Acceptance: a missing -db file fails at startup with an error naming the resolved path.
// run returns before it opens anything, so the file is still absent afterwards. (That
// the read-only open itself never creates files is internal/db's concern, not this test's.)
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

// A -db that is a SQLite file without the league schema fails at startup, naming the
// path, instead of starting a server whose every tool call fails.
func TestRunRejectsDBWithoutSchema(t *testing.T) {
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "empty.db")
	conn, err := db.Open(t.Context(), dbPath) // creates the file; no migrations
	if err != nil {
		t.Fatalf("create empty db: %v", err)
	}
	if err := conn.Close(); err != nil {
		t.Fatalf("close empty db: %v", err)
	}

	err = runExpectingError(t, []string{"-db", dbPath}, t.TempDir())

	if !strings.Contains(err.Error(), dbPath) {
		t.Errorf("error %q does not name the db path %q", err, dbPath)
	}
}

// A -db that is not a SQLite file at all (here: flags swapped, so it points at a
// .docx) fails at startup, naming the path.
func TestRunRejectsNonSQLiteDB(t *testing.T) {
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "constitution.docx")
	if err := os.WriteFile(dbPath, []byte("PK\x03\x04 this is a zip, not a database"), 0o644); err != nil {
		t.Fatalf("write fake docx: %v", err)
	}

	err := runExpectingError(t, []string{"-db", dbPath}, t.TempDir())

	if !strings.Contains(err.Error(), dbPath) {
		t.Errorf("error %q does not name the db path %q", err, dbPath)
	}
}

// A -db that names a directory fails at startup with an error saying so.
func TestRunRejectsDirectoryDB(t *testing.T) {
	dir := t.TempDir()

	err := runExpectingError(t, []string{"-db", dir}, t.TempDir())

	if !strings.Contains(err.Error(), dir) || !strings.Contains(err.Error(), "directory") {
		t.Errorf("error = %q, want it to name %q and say it is a directory", err, dir)
	}
}

// A -constitution path that doesn't exist still lets the server start (ticket 7), but
// it is reported on stderr with the resolved path, so a typo isn't silent.
func TestRunLogsMissingConstitution(t *testing.T) {
	exeDir := t.TempDir()
	makeDB(t, filepath.Join(exeDir, "league.db"))
	want := filepath.Join(exeDir, "data", "constitution.docx")
	var stderr syncBuffer

	_, stop := startServer(t, []string{
		"-db", "league.db",
		"-constitution", filepath.Join("data", "constitution.docx"),
	}, exeDir, &stderr)
	if err := stop(); err != nil {
		t.Errorf("run returned %v after cancel, want nil", err)
	}

	if got := stderr.String(); !strings.Contains(got, want) || !strings.Contains(got, "constitution") {
		t.Errorf("stderr = %q, want a constitution warning naming %q", got, want)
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

// -h prints usage to stderr and returns nil without serving, so the process exits 0.
func TestRunHelpReturnsNil(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), testTimeout)
	defer cancel()
	serverT, _ := mcp.NewInMemoryTransports()
	var stderr syncBuffer

	if err := run(ctx, []string{"-h"}, t.TempDir(), &stderr, serverT); err != nil {
		t.Errorf("run(-h) = %v, want nil", err)
	}
	if got := stderr.String(); !strings.Contains(got, "-db") {
		t.Errorf("stderr = %q, want usage that mentions -db", got)
	}
}

// exeDirOf follows symlinks, so relative paths resolve next to the real binary,
// not next to a symlink that points at it.
func TestExeDirOfResolvesSymlink(t *testing.T) {
	realDir := t.TempDir()
	exe := filepath.Join(realDir, "ffmcp-server")
	if err := os.WriteFile(exe, nil, 0o755); err != nil {
		t.Fatalf("write fake executable: %v", err)
	}
	link := filepath.Join(t.TempDir(), "ffmcp-server")
	if err := os.Symlink(exe, link); err != nil {
		// Windows without Developer Mode can't create symlinks; macOS and Linux run this.
		t.Skipf("cannot create a symlink on this machine: %v", err)
	}
	want, err := filepath.EvalSymlinks(realDir)
	if err != nil {
		t.Fatalf("EvalSymlinks(%q): %v", realDir, err)
	}

	if got := exeDirOf(link); got != want {
		t.Errorf("exeDirOf(%q) = %q, want %q", link, got, want)
	}
}

// When the executable path can't be resolved, exeDirOf falls back to its directory.
func TestExeDirOfUnresolvableFallsBack(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "gone", "ffmcp-server")

	if got, want := exeDirOf(exe), filepath.Dir(exe); got != want {
		t.Errorf("exeDirOf(%q) = %q, want %q", exe, got, want)
	}
}
