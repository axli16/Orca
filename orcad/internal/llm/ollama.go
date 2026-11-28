// Package llm talks to a local Ollama server, or to Claude (Haiku) through the Claude Code CLI.
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"
)

type Client struct {
	URL, Model string
	HTTP       *http.Client
	Backend    string // "claude": use the Claude Code subscription (always Haiku); otherwise Ollama
	ClaudePath string
}

type Extracted struct {
	Text     string `json:"text"`    // short title shown in the panel
	Details  string `json:"details"` // the whole task, turned into the hidden prompt
	Project  string `json:"project"`
	UserOnly bool   `json:"user_only"` // only the user can do it; Claude Code never runs it
}

const tasksSchema = `{"type":"object","properties":{"tasks":{"type":"array","items":{"type":"object","properties":{"text":{"type":"string"},"details":{"type":"string"},"project":{"type":"string"},"user_only":{"type":"boolean"}},"required":["text","details","project","user_only"]}}},"required":["tasks"]}`

// Tasks are meant to be worth a long Claude Code run, so small steps are merged or dropped.
const extractSystem = `You extract tasks from a free-text session log. Each task starts one long, unattended Claude Code session, so every task must be a substantial unit of work: a feature, a bug fix with its tests, a refactor, a migration or an investigation, typically an hour or more of work. Merge related small steps, follow-ups and nits for the same project into one task that names all of them. Drop anything trivial on its own (a rename, a typo, one setting, a single command, committing, pushing, restarting) unless it folds into a larger task. Return few tasks rather than many; return none if nothing substantial is left. Write "text" as a short title of at most 12 words: one imperative sentence naming the goal, with no list of parts. Write "details" as the whole task: the goal and every part it covers, with the file names, numbers and facts from the log that matter. Set "user_only" to false only if Claude Code can do the whole task alone from a terminal in the project folder: reading and writing code and docs, running builds and tests, git commits and pushes. Set it to true for work only a person can do: hands-on checks of a running UI or device, choices and approvals, physical hardware, logins and accounts, purchases, talking to people. Do not split a task into a Claude part and a person part unless both are substantial; a small person step stays a person task of its own. Person tasks may be short but are merged per project like the rest. Do not return any task already covered by the existing tasks list. The "project" of each task must be exactly one of the known projects, or "" if none fits.`

// The prompt drives one long unattended run, so it spells out context, steps and checks.
const promptSystem = `Write the prompt for one long, unattended Claude Code session that will do the given task in its project folder. Nobody will answer questions during the run, so the prompt must be detailed and self-contained, roughly 300 to 700 words of Markdown with these sections:
## Goal: what done looks like, in two or three sentences.
## Context: the facts from the project status that matter for this task: stack, relevant files and folders, earlier decisions, conventions and lessons learned. Use only facts from the task and the status; where a location is unknown, tell Claude to find it instead of guessing a name.
## Steps: numbered, in order, each concrete enough to act on, covering every part of the task.
## Constraints: keep the change as small as the task allows and in the existing style, respect the recorded decisions, and commit or push only if the task says so.
## Verify: the builds, tests or checks that prove the work is done, and what to do if one fails.
## Report: what to say at the end: what changed, the check results, and anything left that only a person can do.
Return only the prompt text.`

var defaultHTTP = &http.Client{Timeout: 60 * time.Second}

// chat posts one system+user exchange and returns message.content.
func (c *Client) chat(ctx context.Context, system, user string, format json.RawMessage) (string, error) {
	if c.Backend == "claude" {
		return c.claude(ctx, system, user, format)
	}
	req := map[string]any{
		"model":  c.Model,
		"stream": false,
		"messages": []map[string]string{
			{"role": "system", "content": system},
			{"role": "user", "content": user},
		},
	}
	if format != nil {
		req["format"] = format
	}
	body, err := json.Marshal(req)
	if err != nil {
		return "", err
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.URL, "/")+"/api/chat", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	r.Header.Set("Content-Type", "application/json")
	h := c.HTTP
	if h == nil {
		h = defaultHTTP
	}
	resp, err := h.Do(r)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("ollama: status %d", resp.StatusCode)
	}
	var out struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", fmt.Errorf("ollama: bad response: %w", err)
	}
	return out.Message.Content, nil
}

func (c *Client) ExtractTasks(ctx context.Context, logText string, existing []string, projects []string) ([]Extracted, error) {
	user := fmt.Sprintf("Known projects:\n%s\n\nExisting tasks:\n%s\n\nSession log:\n%s",
		strings.Join(projects, "\n"), strings.Join(existing, "\n"), logText)
	content, err := c.chat(ctx, extractSystem, user, json.RawMessage(tasksSchema))
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Tasks []Extracted `json:"tasks"`
	}
	if err := json.Unmarshal([]byte(content), &parsed); err != nil {
		return nil, fmt.Errorf("llm: unparseable tasks: %w", err)
	}
	return parsed.Tasks, nil
}

func (c *Client) BuildPrompt(ctx context.Context, taskText, projectStatus string) (string, error) {
	content, err := c.chat(ctx, promptSystem, fmt.Sprintf("Task:\n%s\n\nProject status:\n%s", taskText, projectStatus), nil)
	if err != nil {
		return "", err
	}
	content = strings.TrimSpace(content)
	if content == "" {
		return "", fmt.Errorf("llm: empty prompt")
	}
	return content, nil
}

// claude runs one headless Claude Code turn on Haiku with no tools, MCP servers or
// settings files, so the global CLAUDE.md ritual cannot run. The user text goes on
// stdin (session logs can pass the Windows command-line limit).
func (c *Client) claude(ctx context.Context, system, user string, format json.RawMessage) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 180*time.Second)
	defer cancel()
	args := []string{"-p", "--model", "haiku", "--tools", "", "--strict-mcp-config", "--no-session-persistence",
		"--setting-sources", "", "--system-prompt", system, "--output-format", "json"}
	if format != nil {
		args = append(args, "--json-schema", string(format))
	}
	path := c.ClaudePath
	if path == "" {
		path = "claude"
	}
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = os.TempDir() // keep project CLAUDE.md files out
	cmd.Stdin = strings.NewReader(user)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	b, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("claude: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	var out struct {
		IsError    bool            `json:"is_error"`
		Result     string          `json:"result"`
		Structured json.RawMessage `json:"structured_output"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return "", fmt.Errorf("claude: bad response: %w", err)
	}
	if out.IsError {
		return "", fmt.Errorf("claude: %s", out.Result)
	}
	if format != nil && len(out.Structured) > 0 && string(out.Structured) != "null" {
		return string(out.Structured), nil
	}
	return out.Result, nil
}
