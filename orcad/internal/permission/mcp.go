package permission

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
)

type rpcReq struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

type rpcErr struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResp struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcErr         `json:"error,omitempty"`
}

const approveSchema = `{"type":"object","properties":{"tool_name":{"type":"string"},"input":{"type":"object"},"tool_use_id":{"type":"string"}},"required":["tool_name","input"]}`

// ServeMCP speaks newline-delimited JSON-RPC 2.0, serving one tool, "approve".
func ServeMCP(in io.Reader, out io.Writer, ask func(tool string, input json.RawMessage) Answer) error {
	r := bufio.NewReader(in)
	reply := func(id json.RawMessage, result any, e *rpcErr) error {
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false) // keep updatedInput as received
		if err := enc.Encode(rpcResp{"2.0", id, result, e}); err != nil {
			return err
		}
		_, err := out.Write(buf.Bytes())
		return err
	}
	for {
		line, rerr := r.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			if err := handle(bytes.TrimSpace(line), reply, ask); err != nil {
				return err
			}
		}
		if rerr == io.EOF {
			return nil
		}
		if rerr != nil {
			return rerr
		}
	}
}

func handle(line []byte, reply func(json.RawMessage, any, *rpcErr) error, ask func(string, json.RawMessage) Answer) error {
	var q rpcReq
	if err := json.Unmarshal(line, &q); err != nil {
		return reply(json.RawMessage("null"), nil, &rpcErr{-32700, "parse error"})
	}
	if q.ID == nil { // notification: never reply
		return nil
	}
	switch q.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		json.Unmarshal(q.Params, &p)
		return reply(q.ID, map[string]any{
			"protocolVersion": p.ProtocolVersion,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "orca", "version": "0.1.0"},
		}, nil)
	case "tools/list":
		return reply(q.ID, map[string]any{"tools": []any{map[string]any{
			"name":        "approve",
			"description": "Ask the user to approve a tool call",
			"inputSchema": json.RawMessage(approveSchema),
		}}}, nil)
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(q.Params, &p); err != nil || p.Name != "approve" {
			return reply(q.ID, nil, &rpcErr{-32602, "unknown tool"})
		}
		var args struct {
			ToolName string          `json:"tool_name"`
			Input    json.RawMessage `json:"input"`
		}
		json.Unmarshal(p.Arguments, &args) // failure leaves args empty, denied below
		var a Answer
		if in := bytes.TrimSpace(args.Input); args.ToolName == "" || len(in) == 0 || in[0] != '{' {
			a = Answer{Message: "invalid approve arguments"}
		} else {
			a = ask(args.ToolName, args.Input)
		}
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		var err error
		if a.Allow {
			err = enc.Encode(struct {
				Behavior     string          `json:"behavior"`
				UpdatedInput json.RawMessage `json:"updatedInput"`
			}{"allow", args.Input})
		} else {
			err = enc.Encode(struct {
				Behavior string `json:"behavior"`
				Message  string `json:"message"`
			}{"deny", a.Message})
		}
		if err != nil {
			return err
		}
		text := string(bytes.TrimSpace(buf.Bytes()))
		return reply(q.ID, map[string]any{"content": []any{map[string]any{"type": "text", "text": text}}}, nil)
	}
	return reply(q.ID, nil, &rpcErr{-32601, "method not found"})
}
