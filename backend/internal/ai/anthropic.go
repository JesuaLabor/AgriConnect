package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

// anthropic speaks the Messages API (https://api.anthropic.com/v1/messages).
type anthropic struct {
	base, key string
	c         *http.Client
}

func (a *anthropic) headers() map[string]string {
	return map[string]string{"x-api-key": a.key, "anthropic-version": "2023-06-01"}
}

func (a *anthropic) Models(ctx context.Context) ([]string, error) {
	res, err := doJSON(ctx, a.c, "GET", a.base+"/v1/models?limit=100", a.headers(), nil)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var out struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := decodeLimited(res.Body, &out); err != nil {
		return nil, &ProviderError{Class: ClassMalformed}
	}
	ids := make([]string, 0, len(out.Data))
	for _, m := range out.Data {
		ids = append(ids, m.ID)
	}
	return ids, nil
}

func (a *anthropic) body(req ChatRequest) map[string]any {
	var msgs []map[string]any
	for _, m := range req.Messages {
		if len(m.ToolResults) > 0 { // all results of one step go in one user message
			blocks := make([]map[string]any, 0, len(m.ToolResults))
			for _, r := range m.ToolResults {
				blocks = append(blocks, map[string]any{"type": "tool_result", "tool_use_id": r.CallID, "content": r.Content, "is_error": r.IsError})
			}
			msgs = append(msgs, map[string]any{"role": "user", "content": blocks})
			continue
		}
		if m.Role == RoleAssistant && len(m.ToolCalls) > 0 {
			var blocks []map[string]any
			if m.Text != "" {
				blocks = append(blocks, map[string]any{"type": "text", "text": m.Text})
			}
			for _, c := range m.ToolCalls {
				var input any = map[string]any{}
				if len(c.Args) > 0 {
					_ = json.Unmarshal(c.Args, &input)
				}
				blocks = append(blocks, map[string]any{"type": "tool_use", "id": c.ID, "name": c.Name, "input": input})
			}
			msgs = append(msgs, map[string]any{"role": "assistant", "content": blocks})
			continue
		}
		msgs = append(msgs, map[string]any{"role": string(m.Role), "content": m.Text})
	}
	max := req.MaxTokens
	if max <= 0 {
		max = 2048
	}
	body := map[string]any{"model": req.Model, "max_tokens": max, "stream": true, "messages": msgs}
	if req.System != "" {
		body["system"] = req.System
	}
	if len(req.Tools) > 0 {
		tools := make([]map[string]any, 0, len(req.Tools))
		for _, t := range req.Tools {
			tools = append(tools, map[string]any{"name": t.Name, "description": t.Description, "input_schema": schemaOrEmpty(t.Schema)})
		}
		body["tools"] = tools
	}
	return body
}

func (a *anthropic) Stream(ctx context.Context, req ChatRequest, emit func(Event) error) error {
	res, err := doJSON(ctx, a.c, "POST", a.base+"/v1/messages", a.headers(), a.body(req))
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var emitFail error // an error from the caller's emit must reach the caller as it is, not as a network error
	raw := emit
	emit = func(ev Event) error {
		if err := raw(ev); err != nil {
			emitFail = err
			return err
		}
		return nil
	}

	type block struct {
		kind, id, name string
		args           strings.Builder
	}
	blocks := map[int]*block{}
	var usage Usage
	var outText strings.Builder
	sawUsage := false

	err = readSSE(res.Body, func(_, data string) error {
		var ev struct {
			Type    string `json:"type"`
			Index   int    `json:"index"`
			Message struct {
				Usage struct {
					In  int `json:"input_tokens"`
					Out int `json:"output_tokens"`
				} `json:"usage"`
			} `json:"message"`
			ContentBlock struct {
				Type string `json:"type"`
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"content_block"`
			Delta struct {
				Type        string `json:"type"`
				Text        string `json:"text"`
				PartialJSON string `json:"partial_json"`
			} `json:"delta"`
			Usage struct {
				In  int `json:"input_tokens"`
				Out int `json:"output_tokens"`
			} `json:"usage"`
		}
		if json.Unmarshal([]byte(data), &ev) != nil {
			return &ProviderError{Class: ClassMalformed}
		}
		switch ev.Type {
		case "message_start":
			usage.In, sawUsage = ev.Message.Usage.In, true
			usage.Out = ev.Message.Usage.Out
		case "content_block_start":
			blocks[ev.Index] = &block{kind: ev.ContentBlock.Type, id: ev.ContentBlock.ID, name: ev.ContentBlock.Name}
		case "content_block_delta":
			b := blocks[ev.Index]
			if b == nil {
				return nil
			}
			switch ev.Delta.Type {
			case "text_delta":
				outText.WriteString(ev.Delta.Text)
				return emit(Event{Kind: EventText, Text: ev.Delta.Text})
			case "input_json_delta":
				b.args.WriteString(ev.Delta.PartialJSON) // tool arguments arrive in pieces
			}
		case "content_block_stop":
			if b := blocks[ev.Index]; b != nil && b.kind == "tool_use" {
				args := b.args.String()
				if strings.TrimSpace(args) == "" {
					args = "{}"
				}
				if !json.Valid([]byte(args)) {
					return &ProviderError{Class: ClassMalformed}
				}
				delete(blocks, ev.Index)
				return emit(Event{Kind: EventToolCall, Call: &ToolCall{ID: b.id, Name: b.name, Args: json.RawMessage(args)}})
			}
		case "message_delta": // the token counts here are cumulative
			if ev.Usage.Out > 0 {
				usage.Out, sawUsage = ev.Usage.Out, true
			}
			if ev.Usage.In > 0 {
				usage.In = ev.Usage.In
			}
		case "error":
			return &ProviderError{Class: ClassUnavailable}
		}
		return nil
	})
	if err != nil {
		if emitFail != nil {
			return emitFail
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return networkError(err)
	}
	if !sawUsage {
		usage = Usage{In: estimateRequest(req), Out: estimateTokens(outText.String()), Estimated: true}
	}
	return emit(Event{Kind: EventUsage, Usage: usage})
}

// estimateRequest is a rough input size for providers that report no usage.
func estimateRequest(req ChatRequest) int {
	n := len(req.System)
	for _, m := range req.Messages {
		n += len(m.Text)
		for _, c := range m.ToolCalls {
			n += len(c.Args)
		}
		for _, r := range m.ToolResults {
			n += len(r.Content)
		}
	}
	for _, t := range req.Tools {
		n += len(t.Description) + 200
	}
	return estimateTokens(strings.Repeat("x", n))
}
