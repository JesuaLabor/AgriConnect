package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
)

// openAI speaks Chat Completions, which OpenAI and most other providers and local servers also speak. No max-tokens
// parameter is sent: its name differs between servers (max_tokens, max_completion_tokens) and some reject one of them,
// so the answer length is capped by the caller, which stops reading the stream.
type openAI struct {
	base, key string
	c         *http.Client
}

func (o *openAI) headers() map[string]string {
	return map[string]string{"Authorization": "Bearer " + o.key}
}

func (o *openAI) Models(ctx context.Context) ([]string, error) {
	res, err := doJSON(ctx, o.c, "GET", o.base+"/models", o.headers(), nil)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	// OpenAI answers {"data":[...]}; some servers (Together) answer a bare array.
	var raw json.RawMessage
	if err := decodeLimited(res.Body, &raw); err != nil {
		return nil, &ProviderError{Class: ClassMalformed}
	}
	type entry struct {
		ID string `json:"id"`
	}
	var list []entry
	var wrapped struct {
		Data []entry `json:"data"`
	}
	if json.Unmarshal(raw, &wrapped) == nil && wrapped.Data != nil {
		list = wrapped.Data
	} else if err := json.Unmarshal(raw, &list); err != nil {
		return nil, &ProviderError{Class: ClassMalformed}
	}
	ids := make([]string, 0, len(list))
	for _, m := range list {
		ids = append(ids, m.ID)
	}
	sort.Strings(ids)
	return ids, nil
}

func (o *openAI) body(req ChatRequest) map[string]any {
	var msgs []map[string]any
	if req.System != "" {
		msgs = append(msgs, map[string]any{"role": "system", "content": req.System})
	}
	for _, m := range req.Messages {
		if len(m.ToolResults) > 0 {
			for _, r := range m.ToolResults {
				msgs = append(msgs, map[string]any{"role": "tool", "tool_call_id": r.CallID, "content": r.Content})
			}
			continue
		}
		if m.Role == RoleAssistant && len(m.ToolCalls) > 0 {
			calls := make([]map[string]any, 0, len(m.ToolCalls))
			for _, c := range m.ToolCalls {
				args := string(c.Args)
				if strings.TrimSpace(args) == "" {
					args = "{}"
				}
				calls = append(calls, map[string]any{"id": c.ID, "type": "function", "function": map[string]any{"name": c.Name, "arguments": args}})
			}
			msg := map[string]any{"role": "assistant", "tool_calls": calls}
			if m.Text != "" {
				msg["content"] = m.Text
			}
			msgs = append(msgs, msg)
			continue
		}
		msgs = append(msgs, map[string]any{"role": string(m.Role), "content": m.Text})
	}
	body := map[string]any{"model": req.Model, "messages": msgs, "stream": true, "stream_options": map[string]any{"include_usage": true}}
	if len(req.Tools) > 0 {
		tools := make([]map[string]any, 0, len(req.Tools))
		for _, t := range req.Tools {
			tools = append(tools, map[string]any{"type": "function", "function": map[string]any{"name": t.Name, "description": t.Description, "parameters": schemaOrEmpty(t.Schema)}})
		}
		body["tools"] = tools
	}
	return body
}

func (o *openAI) Stream(ctx context.Context, req ChatRequest, emit func(Event) error) error {
	res, err := doJSON(ctx, o.c, "POST", o.base+"/chat/completions", o.headers(), o.body(req))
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

	type call struct {
		id, name string
		args     strings.Builder
	}
	calls := map[int]*call{}
	var usage Usage
	sawUsage := false
	var outText strings.Builder
	flushCalls := func() error {
		idx := make([]int, 0, len(calls))
		for i := range calls {
			idx = append(idx, i)
		}
		sort.Ints(idx)
		for _, i := range idx {
			c := calls[i]
			args := strings.TrimSpace(c.args.String())
			if args == "" {
				args = "{}"
			}
			if !json.Valid([]byte(args)) {
				return &ProviderError{Class: ClassMalformed}
			}
			id := c.id
			if id == "" {
				id = fmt.Sprintf("call_%d", i)
			}
			if err := emit(Event{Kind: EventToolCall, Call: &ToolCall{ID: id, Name: c.name, Args: json.RawMessage(args)}}); err != nil {
				return err
			}
		}
		calls = map[int]*call{}
		return nil
	}

	err = readSSE(res.Body, func(_, data string) error {
		if strings.TrimSpace(data) == "[DONE]" {
			return nil
		}
		var ev struct {
			Choices []struct {
				Delta struct {
					Content   string `json:"content"`
					ToolCalls []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
				FinishReason string `json:"finish_reason"`
			} `json:"choices"`
			Usage *struct {
				Prompt     int `json:"prompt_tokens"`
				Completion int `json:"completion_tokens"`
			} `json:"usage"`
		}
		if json.Unmarshal([]byte(data), &ev) != nil {
			return &ProviderError{Class: ClassMalformed}
		}
		if ev.Usage != nil && (ev.Usage.Prompt > 0 || ev.Usage.Completion > 0) {
			usage, sawUsage = Usage{In: ev.Usage.Prompt, Out: ev.Usage.Completion}, true
		}
		for _, ch := range ev.Choices {
			if ch.Delta.Content != "" {
				outText.WriteString(ch.Delta.Content)
				if err := emit(Event{Kind: EventText, Text: ch.Delta.Content}); err != nil {
					return err
				}
			}
			for _, tc := range ch.Delta.ToolCalls { // arguments arrive in pieces, keyed by index
				c := calls[tc.Index]
				if c == nil {
					c = &call{}
					calls[tc.Index] = c
				}
				if tc.ID != "" {
					c.id = tc.ID
				}
				if tc.Function.Name != "" {
					c.name = tc.Function.Name
				}
				c.args.WriteString(tc.Function.Arguments)
			}
			if ch.FinishReason != "" {
				if err := flushCalls(); err != nil {
					return err
				}
			}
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
	if err := flushCalls(); err != nil { // a server that never sent a finish reason
		return err
	}
	if !sawUsage {
		usage = Usage{In: estimateRequest(req), Out: estimateTokens(outText.String()), Estimated: true}
	}
	return emit(Event{Kind: EventUsage, Usage: usage})
}
