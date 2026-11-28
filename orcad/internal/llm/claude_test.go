package llm

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
)

// With ORCA_FAKE_CLAUDE set, the test binary stands in for the claude CLI:
// it checks the flags, echoes stdin into "result" and prints the env value as the reply.
func TestMain(m *testing.M) {
	if reply, ok := os.LookupEnv("ORCA_FAKE_CLAUDE"); ok {
		args := strings.Join(os.Args[1:], " ")
		if !strings.Contains(args, "--model haiku") || !strings.Contains(args, "--tools  ") {
			fmt.Fprint(os.Stderr, "bad args: ", args)
			os.Exit(1)
		}
		in, _ := io.ReadAll(os.Stdin)
		fmt.Print(strings.ReplaceAll(reply, "STDIN", strings.ReplaceAll(string(in), "\n", " ")))
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func fakeClaude(t *testing.T, reply string) *Client {
	t.Setenv("ORCA_FAKE_CLAUDE", reply)
	return &Client{Backend: "claude", ClaudePath: os.Args[0]}
}

func TestClaudeExtract(t *testing.T) {
	c := fakeClaude(t, `{"is_error":false,"result":"x","structured_output":{"tasks":[{"text":"Write README","project":"Tyr"}]}}`)
	got, err := c.ExtractTasks(context.Background(), "log", nil, []string{"Tyr"})
	if err != nil || len(got) != 1 || got[0].Text != "Write README" || got[0].Project != "Tyr" {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestClaudePromptUsesStdin(t *testing.T) {
	c := fakeClaude(t, `{"is_error":false,"result":"STDIN"}`)
	got, err := c.BuildPrompt(context.Background(), "fix it", "status")
	if err != nil || !strings.Contains(got, "fix it") {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestClaudeError(t *testing.T) {
	c := fakeClaude(t, `{"is_error":true,"result":"Not logged in"}`)
	if _, err := c.BuildPrompt(context.Background(), "t", "s"); err == nil || !strings.Contains(err.Error(), "Not logged in") {
		t.Fatalf("err = %v", err)
	}
}
