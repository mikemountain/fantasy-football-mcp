// Command server runs the ffmcp read-only MCP server over stdio.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func main() {
	if err := run(context.Background(), os.Args[1:], "", &mcp.StdioTransport{}); err != nil {
		fmt.Fprintln(os.Stderr, "ffmcp:", err)
		os.Exit(1)
	}
}

// run parses args, opens the database read-only and serves MCP on t until ctx ends.
// Relative -db and -constitution paths resolve against exeDir.
// TODO(ticket 0 [red]): stub; the [green] commit implements it.
func run(ctx context.Context, args []string, exeDir string, t mcp.Transport) error {
	return errors.New("not implemented")
}
