package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// gemini speaks generateContent (https://generativelanguage.googleapis.com/v1beta/models/{model}:streamGenerateContent).
type gemini struct {
	base, key string
	c         *http.Client
}

func (g *gemini) headers() map[string]string { return map[string]string{"x-goog-api-key": g.key} }

func (g *gemini) Models(ctx context.Context) ([]string, error) {
	res, err := doJSON(ctx, g.c, "GET", g.base+"/v1beta/models?pageSize=200", g.headers(), nil)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var out struct {
		Models []struct {
			Name    string   `json:"name"`
			Methods []string `json:"supportedGenerationMethods"`
		} `json:"models"`
	}
	if err := decodeLimited(res.Body, &out); err != nil {
		return nil, &ProviderError{Class: ClassMalformed}
	}
	var ids []string
	for _, m := range out.Models {
		for _, method := range m.Methods {
			if method == "generateContent" {
				ids = append(ids, strings.TrimPrefix(m.Name, "models/"))
				break
			}
		}
	}
	sort.Strings(ids)
	return ids, nil
}

func (g *gemini) body(req ChatRequest) map[string]any {
	var contents []map[string]any
	for _, m := range req.Messages {
		if len(m.ToolResults) > 0 { // function results go back as a user turn
			parts := make([]map[string]any, 0, len(m.ToolResults))
			for _, r := range m.ToolResults {
				parts = append(parts, map[string]any{"functionResponse": map[string]any{"name": r.Name, "response": map[string]any{"result": r.Content}}})
			}
			contents = append(contents, map[string]any{"role": "user", "parts": parts})
			continue
		}
		if m.Role == RoleAssistant {
			var parts []map[string]any
			if m.Text != "" {
				parts = append(parts, map[string]any{"text": m.Text})
			}
			for _, c := range m.ToolCalls {
				var args any = map[string]any{}
				if len(c.Args) > 0 {
					_ = json.Unmarshal(c.Args, &args)
				}
				part := map[string]any{"functionCall": map[string]any{"name": c.Name, "args": args}}
				if c.Extra != "" {
					part["thoughtSignature"] = c.Extra // Gemini 3 wants its signature back with the call
				}
				parts = append(parts, part)
			}
			contents = append(contents, map[string]any{"role": "model", "parts": parts})
			continue
		}
		contents = append(contents, map[string]any{"role": "user", "parts": []map[string]any{{"text": m.Text}}})
	}
	body := map[string]any{"contents": contents}
	if req.System != "" {
		body["systemInstruction"] = map[string]any{"parts": []map[string]any{{"text": req.System}}}
	}
	if len(req.Tools) > 0 {
		decls := make([]map[string]any, 0, len(req.Tools))
		for _, t := range req.Tools {
			d := map[string]any{"name": t.Name, "description": t.Description}
			if props, _ := t.Schema["properties"].(map[string]any); len(props) > 0 { // an empty parameter object is refused
				d["parameters"] = t.Schema
			}
			decls = append(decls, d)
		}
		body["tools"] = []map[string]any{{"functionDeclarations": decls}}
	}
	if req.MaxTokens > 0 {
		body["generationConfig"] = map[string]any{"maxOutputTokens": req.MaxTokens}
	}
	return body
}

func (g *gemini) Stream(ctx context.Context, req ChatRequest, emit func(Event) error) error {
	u := g.base + "/v1beta/models/" + url.PathEscape(req.Model) + ":streamGenerateContent?alt=sse"
	res, err := doJSON(ctx, g.c, "POST", u, g.headers(), g.body(req))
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

	var usage Usage
	sawUsage := false
	var outText strings.Builder
	n := 0
	err = readSSE(res.Body, func(_, data string) error {
		var ev struct {
			Candidates []struct {
				Content struct {
					Parts []struct {
						Text         string `json:"text"`
						Thought      bool   `json:"thought"`
						Signature    string `json:"thoughtSignature"`
						FunctionCall *struct {
							Name string          `json:"name"`
							Args json.RawMessage `json:"args"`
						} `json:"functionCall"`
					} `json:"parts"`
				} `json:"content"`
			} `json:"candidates"`
			Usage *struct {
				Prompt     int `json:"promptTokenCount"`
				Candidates int `json:"candidatesTokenCount"`
				Thoughts   int `json:"thoughtsTokenCount"`
			} `json:"usageMetadata"`
		}
		if json.Unmarshal([]byte(data), &ev) != nil {
			return &ProviderError{Class: ClassMalformed}
		}
		if ev.Usage != nil && (ev.Usage.Prompt > 0 || ev.Usage.Candidates > 0) {
			usage, sawUsage = Usage{In: ev.Usage.Prompt, Out: ev.Usage.Candidates + ev.Usage.Thoughts}, true
		}
		for _, cand := range ev.Candidates {
			for _, p := range cand.Content.Parts {
				switch {
				case p.FunctionCall != nil:
					args := p.FunctionCall.Args
					if len(args) == 0 {
						args = json.RawMessage("{}")
					}
					n++
					if err := emit(Event{Kind: EventToolCall, Call: &ToolCall{ID: "call_" + strconv.Itoa(n), Name: p.FunctionCall.Name, Args: args, Extra: p.Signature}}); err != nil {
						return err
					}
				case p.Text != "" && !p.Thought:
					outText.WriteString(p.Text)
					if err := emit(Event{Kind: EventText, Text: p.Text}); err != nil {
						return err
					}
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
	if !sawUsage {
		usage = Usage{In: estimateRequest(req), Out: estimateTokens(outText.String()), Estimated: true}
	}
	return emit(Event{Kind: EventUsage, Usage: usage})
}
