// Command server runs the ffmcp read-only MCP server over stdio.
//
// Usage:
//
//	server -db /abs/path/league.db [-constitution /abs/path/constitution.docx]
//
// Relative paths resolve against the executable's directory, never the working
// directory, because MCP clients launch the server from an unknown directory.
// stdout is the MCP transport; all logging goes to stderr.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"time"

	"ffmcp/internal/analytics"
	"ffmcp/internal/db"
	"ffmcp/internal/mcpserver"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const openTimeout = 2 * time.Second

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, "ffmcp: locate executable:", err)
		os.Exit(1)
	}

	if err := run(ctx, os.Args[1:], exeDirOf(exe), os.Stderr, &mcp.StdioTransport{}); err != nil {
		fmt.Fprintln(os.Stderr, "ffmcp:", err)
		os.Exit(1)
	}
}

// exeDirOf returns the directory of the executable at exe.
func exeDirOf(exe string) string {
	return filepath.Dir(exe)
}

// run parses args, opens the database read-only and serves MCP on t until ctx ends.
// Relative -db and -constitution paths resolve against exeDir. Usage and warnings go to stderr.
func run(ctx context.Context, args []string, exeDir string, stderr io.Writer, t mcp.Transport) error {
	flags := flag.NewFlagSet("server", flag.ContinueOnError)
	flags.SetOutput(stderr)
	dbFlag := flags.String("db", "", "path to league.db (absolute, or relative to the executable)")
	constitutionFlag := flags.String("constitution", "", "path to the constitution .docx (optional; absolute, or relative to the executable)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *dbFlag == "" {
		return errors.New("-db is required")
	}

	dbPath := resolvePath(*dbFlag, exeDir)
	if _, err := os.Stat(dbPath); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("database not found: %s", dbPath)
		}
		return fmt.Errorf("database %s: %w", dbPath, err)
	}

	// The constitution is optional: a missing file means the resource is absent.
	var constitutionPath string
	if *constitutionFlag != "" {
		constitutionPath = resolvePath(*constitutionFlag, exeDir)
	}

	openCtx, cancel := context.WithTimeout(ctx, openTimeout)
	conn, err := db.OpenReadOnly(openCtx, dbPath)
	cancel()
	if err != nil {
		return err
	}
	defer conn.Close()

	repo, err := analytics.New(conn, dbPath)
	if err != nil {
		return err
	}

	srv := mcpserver.New(mcpserver.Deps{Repo: repo, ConstitutionPath: constitutionPath})
	if err := srv.Run(ctx, t); err != nil && !errors.Is(err, context.Canceled) {
		return err
	}
	return nil
}

// resolvePath returns p if it is absolute, otherwise p joined to exeDir.
// It never consults the working directory.
func resolvePath(p, exeDir string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Join(exeDir, p)
}
