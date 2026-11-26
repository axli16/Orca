package permission

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func runMCP(t *testing.T, in string, allow bool) []string {
	t.Helper()
	var out strings.Builder
	err := ServeMCP(strings.NewReader(in), &out, func(tool string, input json.RawMessage) Answer {
		if tool != "Write" || string(input) != `{"path":"a"}` {
			t.Errorf("ask got %s %s", tool, input)
		}
		if allow {
			return Answer{Allow: true}
		}
		return Answer{Message: "no"}
	})
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(out.String()), "\n")
}

func TestMCPFlow(t *testing.T) {
	in := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"approve","arguments":{"tool_name":"Write","input":{"path":"a"},"tool_use_id":"x"}}}
{"jsonrpc":"2.0","id":4,"method":"bogus"}
{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"other"}}
not json
`
	l := runMCP(t, in, true)
	if len(l) != 6 {
		t.Fatalf("want 6 replies, got %d: %v", len(l), l)
	}
	if l[0] != `{"jsonrpc":"2.0","id":1,"result":{"capabilities":{"tools":{}},"protocolVersion":"2025-03-26","serverInfo":{"name":"orca","version":"0.1.0"}}}` {
		t.Errorf("init: %s", l[0])
	}
	if !strings.Contains(l[1], `"name":"approve"`) || !strings.Contains(l[1], `"tool_use_id"`) {
		t.Errorf("list: %s", l[1])
	}
	want := `{"jsonrpc":"2.0","id":3,"result":{"content":[{"text":"{\"behavior\":\"allow\",\"updatedInput\":{\"path\":\"a\"}}","type":"text"}]}}`
	if l[2] != want {
		t.Errorf("allow: %s", l[2])
	}
	if !strings.Contains(l[3], `"code":-32601`) {
		t.Errorf("bogus: %s", l[3])
	}
	if !strings.Contains(l[4], `"code":-32602`) {
		t.Errorf("other: %s", l[4])
	}
	if !strings.Contains(l[5], `"code":-32700`) || !strings.Contains(l[5], `"id":null`) {
		t.Errorf("parse: %s", l[5])
	}
}

func TestMCPDeny(t *testing.T) {
	in := `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"approve","arguments":{"tool_name":"Write","input":{"path":"a"},"tool_use_id":"x"}}}` + "\n"
	l := runMCP(t, in, false)
	want := `{"jsonrpc":"2.0","id":3,"result":{"content":[{"text":"{\"behavior\":\"deny\",\"message\":\"no\"}","type":"text"}]}}`
	if l[0] != want {
		t.Errorf("deny: %s", l[0])
	}
}

func TestMCPMalformedArgsDeny(t *testing.T) {
	want := `{"jsonrpc":"2.0","id":3,"result":{"content":[{"text":"{\"behavior\":\"deny\",\"message\":\"invalid approve arguments\"}","type":"text"}]}}`
	for _, args := range []string{`{}`, `"str"`, `{"tool_name":"Write","input":null}`, `{"tool_name":"Write","input":"x"}`, `{"input":{"a":1}}`} {
		in := `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"approve","arguments":` + args + `}}` + "\n"
		var out strings.Builder
		err := ServeMCP(strings.NewReader(in), &out, func(string, json.RawMessage) Answer {
			t.Errorf("ask called for %s", args)
			return Answer{Allow: true}
		})
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(out.String()); got != want {
			t.Errorf("args %s: %s", args, got)
		}
	}
}

func TestMCPCancelledBrokerDeny(t *testing.T) {
	b := NewBroker(nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	in := `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"approve","arguments":{"tool_name":"Write","input":{"path":"a"}}}}` + "\n"
	var out strings.Builder
	ServeMCP(strings.NewReader(in), &out, func(tool string, input json.RawMessage) Answer {
		return b.Ask(ctx, "t", tool, input)
	})
	if !strings.Contains(out.String(), `\"behavior\":\"deny\",\"message\":\"cancelled\"`) {
		t.Errorf("got %s", out.String())
	}
}
