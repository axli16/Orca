package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func serve(t *testing.T, content string, got *string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if got != nil {
			*got = string(b)
		}
		if r.URL.Path != "/api/chat" {
			t.Errorf("path = %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		out, _ := json.Marshal(map[string]any{"message": map[string]string{"content": content}})
		w.Write(out)
	}))
}

func TestExtractParses(t *testing.T) {
	var body string
	s := serve(t, `{"tasks":[{"text":"Update GenICam XML registers","project":"Orca"}]}`, &body)
	defer s.Close()
	c := &Client{URL: s.URL, Model: "m1"}
	got, err := c.ExtractTasks(context.Background(), "log", []string{"old"}, []string{"Orca"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Text != "Update GenICam XML registers" || got[0].Project != "Orca" {
		t.Fatalf("got %+v", got)
	}
	if !strings.Contains(body, `"stream":false`) || !strings.Contains(body, `"m1"`) {
		t.Fatalf("body = %s", body)
	}
}

func TestExtractMalformed(t *testing.T) {
	s := serve(t, "not json", nil)
	defer s.Close()
	c := &Client{URL: s.URL, Model: "m"}
	if _, err := c.ExtractTasks(context.Background(), "log", nil, nil); err == nil {
		t.Fatal("want error")
	}
}

func TestExtractDown(t *testing.T) {
	s := serve(t, "", nil)
	s.Close()
	c := &Client{URL: s.URL, Model: "m"}
	if _, err := c.ExtractTasks(context.Background(), "log", nil, nil); err == nil {
		t.Fatal("want error")
	}
}

func TestBuildPrompt(t *testing.T) {
	s := serve(t, "Do the thing.", nil)
	defer s.Close()
	c := &Client{URL: s.URL, Model: "m"}
	got, err := c.BuildPrompt(context.Background(), "task", "status")
	if err != nil || got != "Do the thing." {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestBuildPromptEmpty(t *testing.T) {
	s := serve(t, "  \n", nil)
	defer s.Close()
	c := &Client{URL: s.URL, Model: "m"}
	if _, err := c.BuildPrompt(context.Background(), "task", "status"); err == nil {
		t.Fatal("want error")
	}
}
