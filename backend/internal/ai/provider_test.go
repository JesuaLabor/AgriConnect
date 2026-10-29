package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/netguard"
)

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

type seen struct {
	mu      sync.Mutex
	path    string
	headers http.Header
	body    map[string]any
}

// serve answers every request with the fixture and records what the adapter sent.
func serve(t *testing.T, status int, body string) (*httptest.Server, *seen) {
	t.Helper()
	s := &seen{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		s.path, s.headers = r.URL.RequestURI(), r.Header.Clone()
		s.body = nil
		_ = json.Unmarshal(raw, &s.body)
		s.mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv, s
}

func provider(t *testing.T, kind, url string) Provider {
	t.Helper()
	p, err := NewProvider(kind, url, "sk-test-key", netguard.NewClient(true))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

type outcome struct {
	text  string
	calls []ToolCall
	usage Usage
}

func run(t *testing.T, p Provider, req ChatRequest) (outcome, error) {
	t.Helper()
	var o outcome
	err := p.Stream(context.Background(), req, func(e Event) error {
		switch e.Kind {
		case EventText:
			o.text += e.Text
		case EventToolCall:
			o.calls = append(o.calls, *e.Call)
		case EventUsage:
			o.usage = e.Usage
		}
		return nil
	})
	return o, err
}

var weatherTool = ToolDef{Name: "get_weather", Description: "weather", Schema: map[string]any{"type": "object", "properties": map[string]any{"location": map[string]any{"type": "string"}}}}

func baseReq() ChatRequest {
	return ChatRequest{Model: "m", System: "be helpful", Messages: []Message{{Role: RoleUser, Text: "weather?"}}, Tools: []ToolDef{weatherTool}}
}

func TestAnthropicStreamsTextAndAssemblesToolArguments(t *testing.T) {
	srv, s := serve(t, 200, fixture(t, "anthropic_tool.sse"))
	o, err := run(t, provider(t, "anthropic", srv.URL), baseReq())
	if err != nil {
		t.Fatal(err)
	}
	if o.text != "Okay, let me check the weather for San Francisco, CA:" {
		t.Errorf("text = %q", o.text)
	}
	if len(o.calls) != 1 || o.calls[0].ID != "toolu_01T1x1fJ34qAmk2tNTrN7Up6" || o.calls[0].Name != "get_weather" || string(o.calls[0].Args) != `{"location": "San Francisco, CA"}` {
		t.Errorf("calls = %+v", o.calls)
	}
	if o.usage.In != 472 || o.usage.Out != 89 || o.usage.Estimated {
		t.Errorf("usage = %+v", o.usage)
	}
	if s.path != "/v1/messages" || s.headers.Get("x-api-key") != "sk-test-key" || s.headers.Get("anthropic-version") != "2023-06-01" {
		t.Errorf("request: %s %v", s.path, s.headers)
	}
	if s.body["stream"] != true || s.body["max_tokens"] == nil || s.body["system"] != "be helpful" || s.body["tools"] == nil {
		t.Errorf("body: %v", s.body)
	}
}

func TestOpenAIStreamsTextAndAssemblesParallelToolCalls(t *testing.T) {
	srv, s := serve(t, 200, fixture(t, "openai_tool.sse"))
	o, err := run(t, provider(t, "openai_compat", srv.URL), baseReq())
	if err != nil {
		t.Fatal(err)
	}
	if o.text != "Let me look that up." {
		t.Errorf("text = %q", o.text)
	}
	if len(o.calls) != 2 || o.calls[0].ID != "call_abc" || string(o.calls[0].Args) != `{"location":"San Francisco, CA"}` || o.calls[1].Name != "get_time" || string(o.calls[1].Args) != "{}" {
		t.Errorf("calls = %+v", o.calls)
	}
	if o.usage.In != 82 || o.usage.Out != 31 {
		t.Errorf("usage = %+v", o.usage)
	}
	if s.path != "/chat/completions" || s.headers.Get("Authorization") != "Bearer sk-test-key" {
		t.Errorf("request: %s %v", s.path, s.headers)
	}
	if _, has := s.body["max_tokens"]; has {
		t.Error("max_tokens sent: its name differs between servers")
	}
	msgs := s.body["messages"].([]any)
	if first := msgs[0].(map[string]any); first["role"] != "system" {
		t.Errorf("first message: %v", first)
	}
}

func TestGeminiStreamsTextAndKeepsTheThoughtSignature(t *testing.T) {
	srv, s := serve(t, 200, fixture(t, "gemini_tool.sse"))
	o, err := run(t, provider(t, "gemini", srv.URL), baseReq())
	if err != nil {
		t.Fatal(err)
	}
	if o.text != "Let me look that up." {
		t.Errorf("text = %q", o.text)
	}
	if len(o.calls) != 1 || o.calls[0].Name != "get_weather" || o.calls[0].Extra != "sig-123" || !strings.Contains(string(o.calls[0].Args), "San Francisco") {
		t.Errorf("calls = %+v", o.calls)
	}
	if o.usage.In != 40 || o.usage.Out != 12 {
		t.Errorf("usage = %+v", o.usage)
	}
	if !strings.HasPrefix(s.path, "/v1beta/models/m:streamGenerateContent?alt=sse") || s.headers.Get("x-goog-api-key") != "sk-test-key" {
		t.Errorf("request: %s %v", s.path, s.headers)
	}
	if s.body["systemInstruction"] == nil || s.body["tools"] == nil {
		t.Errorf("body: %v", s.body)
	}
}

// The next turn must send the tool call back with its result, in each provider's own shape.
func TestToolRoundTripIsSentInEachProvidersShape(t *testing.T) {
	call := ToolCall{ID: "id1", Name: "get_weather", Args: json.RawMessage(`{"location":"SF"}`), Extra: "sig-123"}
	req := baseReq()
	req.Messages = append(req.Messages,
		Message{Role: RoleAssistant, Text: "checking", ToolCalls: []ToolCall{call}},
		Message{Role: RoleUser, ToolResults: []ToolResult{{CallID: "id1", Name: "get_weather", Content: "sunny"}, {CallID: "id2", Name: "get_time", Content: "noon"}}})
	tail := `{"type":"message_stop"}`

	srv, s := serve(t, 200, "data: "+tail+"\n\n")
	if _, err := run(t, provider(t, "anthropic", srv.URL), req); err != nil {
		t.Fatal(err)
	}
	msgs := s.body["messages"].([]any)
	asst := msgs[1].(map[string]any)["content"].([]any)
	if asst[1].(map[string]any)["type"] != "tool_use" || asst[1].(map[string]any)["id"] != "id1" {
		t.Errorf("anthropic assistant blocks: %v", asst)
	}
	results := msgs[2].(map[string]any)["content"].([]any)
	if len(results) != 2 || results[0].(map[string]any)["type"] != "tool_result" || results[0].(map[string]any)["tool_use_id"] != "id1" {
		t.Errorf("anthropic results (must be one message): %v", msgs[2])
	}

	srv, s = serve(t, 200, "data: [DONE]\n\n")
	if _, err := run(t, provider(t, "openai_compat", srv.URL), req); err != nil {
		t.Fatal(err)
	}
	om := s.body["messages"].([]any) // system, user, assistant, tool, tool
	if len(om) != 5 || om[2].(map[string]any)["tool_calls"] == nil || om[3].(map[string]any)["role"] != "tool" || om[3].(map[string]any)["tool_call_id"] != "id1" || om[4].(map[string]any)["tool_call_id"] != "id2" {
		t.Errorf("openai messages: %v", om)
	}

	srv, s = serve(t, 200, "data: {}\n\n")
	if _, err := run(t, provider(t, "gemini", srv.URL), req); err != nil {
		t.Fatal(err)
	}
	gc := s.body["contents"].([]any)
	model := gc[1].(map[string]any)
	if model["role"] != "model" {
		t.Errorf("gemini roles: %v", gc)
	}
	var sawSig bool
	for _, p := range model["parts"].([]any) {
		if p.(map[string]any)["thoughtSignature"] == "sig-123" {
			sawSig = true
		}
	}
	if !sawSig {
		t.Errorf("the thought signature was not sent back: %v", model)
	}
	if fr := gc[2].(map[string]any)["parts"].([]any); len(fr) != 2 || fr[0].(map[string]any)["functionResponse"] == nil {
		t.Errorf("gemini results: %v", gc[2])
	}
}

func TestErrorsAreClassifiedAndNeverEchoTheProviderBody(t *testing.T) {
	for kind, url := range map[string]string{"anthropic": "", "openai_compat": "", "gemini": ""} {
		for status, class := range map[int]string{401: ClassAuth, 403: ClassAuth, 429: ClassQuota, 404: ClassNotFound, 400: ClassBadRequest, 500: ClassUnavailable, 503: ClassUnavailable} {
			srv, _ := serve(t, status, `{"error":"SECRET-LEAK sk-test-key"}`)
			_ = url
			_, err := run(t, provider(t, kind, srv.URL), baseReq())
			if !IsClass(err, class) {
				t.Errorf("%s %d: %v, want class %s", kind, status, err, class)
			}
			if err != nil && (strings.Contains(err.Error(), "SECRET-LEAK") || strings.Contains(err.Error(), "sk-test-key")) {
				t.Errorf("%s %d: the error repeats the provider's reply: %v", kind, status, err)
			}
		}
	}
}

func TestMalformedStreamsFailInsteadOfHanging(t *testing.T) {
	for kind, body := range map[string]string{
		"anthropic":     "event: content_block_delta\ndata: {not json\n\n",
		"openai_compat": "data: {not json\n\n",
		"gemini":        "data: {not json\n\n",
	} {
		srv, _ := serve(t, 200, body)
		if _, err := run(t, provider(t, kind, srv.URL), baseReq()); !IsClass(err, ClassMalformed) {
			t.Errorf("%s: %v", kind, err)
		}
	}
	// a tool call whose arguments never become valid JSON
	srv, _ := serve(t, 200, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"c\",\"function\":{\"name\":\"x\",\"arguments\":\"{\\\"a\\\":\"}}]},\"finish_reason\":\"tool_calls\"}]}\n\n")
	if _, err := run(t, provider(t, "openai_compat", srv.URL), baseReq()); !IsClass(err, ClassMalformed) {
		t.Errorf("broken tool arguments: %v", err)
	}
}

func TestMissingUsageIsEstimated(t *testing.T) {
	srv, _ := serve(t, 200, "data: {\"choices\":[{\"delta\":{\"content\":\"hello there\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	o, err := run(t, provider(t, "openai_compat", srv.URL), baseReq())
	if err != nil || !o.usage.Estimated || o.usage.In == 0 || o.usage.Out == 0 {
		t.Errorf("usage = %+v, %v", o.usage, err)
	}
}

func TestVeryLongToolArgumentsAreNotCut(t *testing.T) {
	big := strings.Repeat("x", 300_000)
	chunk, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"tool_calls": []any{map[string]any{"index": 0, "id": "c", "function": map[string]any{"name": "t", "arguments": `{"v":"` + big + `"}`}}}}, "finish_reason": "tool_calls"}}})
	srv, _ := serve(t, 200, "data: "+string(chunk)+"\n\ndata: [DONE]\n\n")
	o, err := run(t, provider(t, "openai_compat", srv.URL), baseReq())
	if err != nil || len(o.calls) != 1 || len(o.calls[0].Args) < 300_000 {
		t.Fatalf("long line: %v %d", err, len(o.calls))
	}
}

func TestEmitErrorsReachTheCallerAndStopTheStream(t *testing.T) {
	stop := errors.New("enough")
	for kind, fx := range map[string]string{"anthropic": "anthropic_tool.sse", "openai_compat": "openai_tool.sse", "gemini": "gemini_tool.sse"} {
		srv, _ := serve(t, 200, fixture(t, fx))
		err := provider(t, kind, srv.URL).Stream(context.Background(), baseReq(), func(Event) error { return stop })
		if !errors.Is(err, stop) {
			t.Errorf("%s: %v", kind, err)
		}
	}
}

// Cancelling the request must close the upstream connection, so a user who closes the drawer stops spending tokens.
func TestCancellationStopsTheUpstreamRequest(t *testing.T) {
	closed := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		fl := w.(http.Flusher)
		for i := 0; i < 200; i++ {
			io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"x\"}}]}\n\n")
			fl.Flush()
			select {
			case <-r.Context().Done():
				close(closed)
				return
			case <-time.After(20 * time.Millisecond):
			}
		}
	}))
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() {
		errc <- provider(t, "openai_compat", srv.URL).Stream(ctx, baseReq(), func(e Event) error {
			if e.Kind == EventText {
				cancel()
			}
			return nil
		})
	}()
	select {
	case err := <-errc:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Stream did not return after cancellation")
	}
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Error("the upstream request was not cancelled")
	}
}

func TestModelsListsAreParsed(t *testing.T) {
	for kind, body := range map[string]string{
		"anthropic":     `{"data":[{"id":"claude-a"},{"id":"claude-b"}]}`,
		"openai_compat": `{"data":[{"id":"gpt-b"},{"id":"gpt-a"}]}`,
		"gemini":        `{"models":[{"name":"models/gem-a","supportedGenerationMethods":["generateContent"]},{"name":"models/embed","supportedGenerationMethods":["embedContent"]}]}`,
	} {
		srv, s := serve(t, 200, body)
		ids, err := provider(t, kind, srv.URL).Models(context.Background())
		if err != nil || len(ids) == 0 || s.headers == nil {
			t.Errorf("%s: %v %v", kind, ids, err)
		}
		for _, id := range ids {
			if strings.HasPrefix(id, "models/") || id == "embed" {
				t.Errorf("%s: %q should not be listed as is", kind, id)
			}
		}
	}
	// a bare array, as Together answers
	srv, _ := serve(t, 200, `[{"id":"meta-llama/Llama-3.3-70B-Instruct-Turbo"},{"id":"a-model"}]`)
	if ids, err := provider(t, "openai_compat", srv.URL).Models(context.Background()); err != nil || len(ids) != 2 || ids[0] != "a-model" {
		t.Errorf("bare array: %v %v", ids, err)
	}
	srv, _ = serve(t, 200, `"not a list"`)
	if _, err := provider(t, "openai_compat", srv.URL).Models(context.Background()); !IsClass(err, ClassMalformed) {
		t.Errorf("garbage list: %v", err)
	}
	srv, _ = serve(t, 401, "")
	if _, err := provider(t, "openai_compat", srv.URL).Models(context.Background()); !IsClass(err, ClassAuth) {
		t.Errorf("bad key: %v", err)
	}
}

func TestTheGuardedClientBlocksALoopbackProvider(t *testing.T) {
	srv, _ := serve(t, 200, "data: [DONE]\n\n")
	p, _ := NewProvider("openai_compat", srv.URL, "k", netguard.NewClient(false))
	if _, err := run(t, p, baseReq()); !IsClass(err, ClassNetwork) {
		t.Errorf("connected to loopback: %v", err)
	}
}
