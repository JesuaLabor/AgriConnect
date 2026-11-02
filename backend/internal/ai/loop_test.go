package ai

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

// script plays one prepared answer per step and records what it was asked.
type script struct {
	steps [][]Event
	reqs  []ChatRequest
}

func (s *script) Models(context.Context) ([]string, error) { return nil, nil }
func (s *script) Stream(ctx context.Context, req ChatRequest, emit func(Event) error) error {
	s.reqs = append(s.reqs, req)
	i := len(s.reqs) - 1
	if i >= len(s.steps) {
		return errors.New("script exhausted")
	}
	for _, e := range s.steps[i] {
		if err := emit(e); err != nil {
			return err
		}
	}
	return nil
}

func text(t string) Event { return Event{Kind: EventText, Text: t} }
func call(id, name, args string) Event {
	return Event{Kind: EventToolCall, Call: &ToolCall{ID: id, Name: name, Args: json.RawMessage(args)}}
}
func usage(in, out int) Event { return Event{Kind: EventUsage, Usage: Usage{In: in, Out: out}} }

type fnTool struct {
	name string
	run  func(ctx context.Context, args json.RawMessage) (string, error)
}

func (f fnTool) Def() ToolDef { return ToolDef{Name: f.name, Description: f.name} }
func (f fnTool) Run(ctx context.Context, a json.RawMessage) (string, error) {
	return f.run(ctx, a)
}

func agent(p Provider, lim Limits, tools ...Tool) *Agent {
	return &Agent{Provider: p, Model: "m", System: "sys", Tools: tools, Limits: lim}
}

func lim() Limits {
	l := DefaultLimits()
	l.ToolTimeout = 200 * time.Millisecond
	return l
}

func collect() (func(string) error, *strings.Builder) {
	var b strings.Builder
	return func(s string) error { b.WriteString(s); return nil }, &b
}

func TestAnswerWithoutTools(t *testing.T) {
	p := &script{steps: [][]Event{{text("Hello "), text("there"), usage(10, 4)}}}
	on, got := collect()
	r, err := agent(p, lim()).Run(context.Background(), []Message{{Role: RoleUser, Text: "earlier"}, {Role: RoleAssistant, Text: "ok"}}, "hi", on, nil)
	if err != nil || r.Text != "Hello there" || got.String() != "Hello there" || r.Usage.In != 10 || r.Usage.Out != 4 || len(r.ToolsUsed) != 0 {
		t.Fatalf("%+v %v", r, err)
	}
	if n := len(p.reqs[0].Messages); n != 3 || p.reqs[0].Messages[2].Text != "hi" || p.reqs[0].System != "sys" {
		t.Errorf("request: %+v", p.reqs[0])
	}
}

func TestToolRoundTripWrapsTheResultAsData(t *testing.T) {
	p := &script{steps: [][]Event{
		{text("Looking. "), call("c1", "count", `{"x":1}`), usage(10, 5)},
		{text("There are 7."), usage(30, 6)},
	}}
	var seenArgs string
	tool := fnTool{"count", func(_ context.Context, a json.RawMessage) (string, error) {
		seenArgs = string(a)
		return "7 pending", nil
	}}
	on, _ := collect()
	var names []string
	r, err := agent(p, lim(), tool).Run(context.Background(), nil, "how many?", on, func(n string) { names = append(names, n) })
	if err != nil || r.Text != "Looking. There are 7." || seenArgs != `{"x":1}` || len(names) != 1 || r.ToolsUsed[0] != "count" || r.Usage.In != 40 || r.Usage.Out != 11 {
		t.Fatalf("%+v %v %s", r, err, seenArgs)
	}
	second := p.reqs[1].Messages
	if len(second) != 3 || len(second[1].ToolCalls) != 1 || len(second[2].ToolResults) != 1 {
		t.Fatalf("second request messages: %+v", second)
	}
	if c := second[2].ToolResults[0].Content; !strings.HasPrefix(c, untrusted) || !strings.HasSuffix(c, "7 pending") {
		t.Errorf("tool result not labelled as data: %q", c)
	}
	if len(p.reqs[0].Tools) != 1 || p.reqs[0].Tools[0].Name != "count" {
		t.Errorf("tools offered: %+v", p.reqs[0].Tools)
	}
}

func TestUnknownOrHiddenToolsAreRefusedNotRun(t *testing.T) {
	p := &script{steps: [][]Event{{call("c1", "delete_everything", `{}`)}, {text("done")}}}
	ran := false
	tool := fnTool{"count", func(context.Context, json.RawMessage) (string, error) { ran = true; return "", nil }}
	on, _ := collect()
	if _, err := agent(p, lim(), tool).Run(context.Background(), nil, "x", on, nil); err != nil || ran {
		t.Fatalf("%v ran=%v", err, ran)
	}
	if r := p.reqs[1].Messages[2].ToolResults[0]; !r.IsError || !strings.Contains(r.Content, "not available") {
		t.Errorf("result: %+v", r)
	}
}

func TestToolErrorsTimeoutsAndBigResultsAreContained(t *testing.T) {
	p := &script{steps: [][]Event{
		{call("a", "fail", `{}`), call("b", "slow", `{}`), call("c", "big", `{}`)},
		{text("ok")},
	}}
	tools := []Tool{
		fnTool{"fail", func(context.Context, json.RawMessage) (string, error) {
			return "", errors.New("unauthorized to do that")
		}},
		fnTool{"slow", func(ctx context.Context, _ json.RawMessage) (string, error) { <-ctx.Done(); return "", ctx.Err() }},
		fnTool{"big", func(context.Context, json.RawMessage) (string, error) { return strings.Repeat("é", 20_000), nil }},
	}
	on, _ := collect()
	l := lim()
	l.MaxToolBytes = 1000
	if _, err := agent(p, l, tools...).Run(context.Background(), nil, "x", on, nil); err != nil {
		t.Fatal(err)
	}
	rs := p.reqs[1].Messages[2].ToolResults
	if !rs[0].IsError || !strings.Contains(rs[0].Content, "unauthorized") {
		t.Errorf("failing tool: %+v", rs[0])
	}
	if !rs[1].IsError || !strings.Contains(rs[1].Content, "too long") {
		t.Errorf("slow tool: %+v", rs[1])
	}
	if rs[2].IsError || len(rs[2].Content) > 1000+len(untrusted)+100 || !strings.Contains(rs[2].Content, "[Cut:") {
		t.Errorf("big tool: %d bytes", len(rs[2].Content))
	}
	for _, r := range rs {
		if !strings.Contains(r.Content, "�") {
			continue
		}
		t.Errorf("a result was cut inside a character: %q", r.Content[len(r.Content)-40:])
	}
}

func TestLimits(t *testing.T) {
	forever := func(string) *script {
		steps := make([][]Event, 20)
		for i := range steps {
			steps[i] = []Event{call("c", "loop", `{}`), usage(5, 5)}
		}
		return &script{steps: steps}
	}
	runs := 0
	tool := fnTool{"loop", func(context.Context, json.RawMessage) (string, error) { runs++; return "again", nil }}
	on, _ := collect()

	p := forever("steps")
	r, err := agent(p, lim(), tool).Run(context.Background(), nil, "x", on, nil)
	if err != nil || r.Stopped != "steps" || len(p.reqs) != 6 {
		t.Errorf("steps: %+v %v after %d requests", r, err, len(p.reqs))
	}

	// too many calls in one step: only MaxCallsPerStep run
	runs = 0
	p = &script{steps: [][]Event{{call("1", "loop", `{}`), call("2", "loop", `{}`), call("3", "loop", `{}`), call("4", "loop", `{}`), call("5", "loop", `{}`), call("6", "loop", `{}`)}, {text("ok")}}}
	if _, err := agent(p, lim(), tool).Run(context.Background(), nil, "x", on, nil); err != nil || runs != 4 {
		t.Errorf("calls per step: ran %d, %v", runs, err)
	}

	// token budget
	l := lim()
	l.MaxTokens = 15
	p = forever("tokens")
	if r, _ := agent(p, l, tool).Run(context.Background(), nil, "x", on, nil); r.Stopped != "tokens" || len(p.reqs) > 2 {
		t.Errorf("tokens: %+v after %d requests", r, len(p.reqs))
	}

	// answer length
	l = lim()
	l.MaxAnswerChars = 10
	p = &script{steps: [][]Event{{text("0123456789"), text("overflow"), text("never")}}}
	if r, err := agent(p, l).Run(context.Background(), nil, "x", on, nil); err != nil || r.Stopped != "length" {
		t.Errorf("length: %+v %v", r, err)
	}
}

func TestErrorsAndCancellationPropagate(t *testing.T) {
	on, _ := collect()
	if _, err := agent(&script{}, lim()).Run(context.Background(), nil, "x", on, nil); err == nil {
		t.Error("a provider error was swallowed")
	}
	ctx, cancel := context.WithCancel(context.Background())
	p := &script{steps: [][]Event{{call("c", "wait", `{}`)}}}
	tool := fnTool{"wait", func(ctx context.Context, _ json.RawMessage) (string, error) {
		cancel()
		<-ctx.Done()
		return "", ctx.Err()
	}}
	l := lim()
	l.ToolTimeout = 5 * time.Second
	if _, err := agent(p, l, tool).Run(ctx, nil, "x", on, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("cancel during a tool: %v", err)
	}
	// the caller's onText failing (the client left) stops the run
	gone := errors.New("client gone")
	p = &script{steps: [][]Event{{text("a"), text("b")}}}
	if _, err := agent(p, lim()).Run(context.Background(), nil, "x", func(string) error { return gone }, nil); !errors.Is(err, gone) {
		t.Errorf("onText error: %v", err)
	}
}

// A provider that never answers cannot hold a request open: the whole message has a deadline.
type hangs struct{}

func (hangs) Models(context.Context) ([]string, error) { return nil, nil }
func (hangs) Stream(ctx context.Context, _ ChatRequest, _ func(Event) error) error {
	<-ctx.Done()
	return ctx.Err()
}

func TestAProviderThatStallsIsCutOff(t *testing.T) {
	lim := DefaultLimits()
	lim.TotalTimeout = 80 * time.Millisecond
	a := &Agent{Provider: hangs{}, Model: "m", Limits: lim}
	start := time.Now()
	_, err := a.Run(context.Background(), nil, "hi", func(string) error { return nil }, func(string) {})
	if err == nil || time.Since(start) > 2*time.Second {
		t.Fatalf("err=%v after %v", err, time.Since(start))
	}
}
