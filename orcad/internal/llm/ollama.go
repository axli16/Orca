// Package llm talks to a local Ollama server.
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type Client struct {
	URL, Model string
	HTTP       *http.Client
}

type Extracted struct {
	Text    string `json:"text"`
	Project string `json:"project"`
}

const tasksSchema = `{"type":"object","properties":{"tasks":{"type":"array","items":{"type":"object","properties":{"text":{"type":"string"},"project":{"type":"string"}},"required":["text","project"]}}},"required":["tasks"]}`

const extractSystem = `You extract actionable tasks from a free-text session log. Return only actionable tasks, one short single-line sentence each. Do not return any task already present in the existing tasks list. The "project" of each task must be exactly one of the known projects, or "" if none fits.`

const promptSystem = `Write a concise, self-contained Claude Code prompt for the given task, using the project status as context. Return only the prompt text.`

var defaultHTTP = &http.Client{Timeout: 60 * time.Second}

// chat posts one system+user exchange and returns message.content.
func (c *Client) chat(ctx context.Context, system, user string, format json.RawMessage) (string, error) {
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
		return nil, fmt.Errorf("ollama: unparseable tasks: %w", err)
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
		return "", fmt.Errorf("ollama: empty prompt")
	}
	return content, nil
}
