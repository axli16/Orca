// Command orcad is the Orca daemon and its helper commands.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"

	"github.com/axli16/orca/orcad/internal/config"
	"github.com/axli16/orca/orcad/internal/daemon"
	"github.com/axli16/orca/orcad/internal/ipc"
	"github.com/axli16/orca/orcad/internal/permission"
)

func main() {
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	var err error
	switch cmd {
	case "serve":
		err = serve()
	case "mcp-permission":
		// stdout is the MCP channel: never print anything else to it.
		err = permission.ServeMCP(os.Stdin, os.Stdout, ask)
	case "tail":
		if len(os.Args) != 3 {
			err = fmt.Errorf("usage: orcad tail <task-id>")
			break
		}
		err = tail(os.Args[2])
	default:
		err = fmt.Errorf("usage: orcad [serve | mcp-permission | tail <task-id>]")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "orcad:", err)
		os.Exit(1)
	}
}

func serve() error {
	dir, err := config.Dir()
	if err != nil {
		return err
	}
	s, err := config.Load(dir)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	return daemon.Run(ctx, s, dir)
}

func ask(tool string, input json.RawMessage) permission.Answer {
	c, err := ipc.Dial()
	if err != nil {
		return permission.Answer{Message: "orca daemon unreachable: " + err.Error()}
	}
	return daemon.Ask(c, os.Getenv("ORCA_TASK_ID"), tool, input)
}

func tail(taskID string) error {
	dir, err := config.Dir()
	if err != nil {
		return err
	}
	if err := daemon.Tail(filepath.Join(dir, "sessions", taskID+".jsonl"), os.Stdout); err != nil {
		// Hold the window open only on failure, so the error can be read.
		fmt.Fprintln(os.Stderr, "orcad:", err)
		fmt.Println("Press Enter to close")
		bufio.NewReader(os.Stdin).ReadString('\n')
		os.Exit(1)
	}
	return nil
}
