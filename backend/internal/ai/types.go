// Package ai talks to AI providers (Anthropic, OpenAI-compatible servers, Gemini) in one normalised form and runs the
// agent loop that lets a model call tools. It knows nothing about AgriConnect's data: the tools are supplied by the
// service layer, which is where permissions and tenant isolation are enforced.
package ai

import (
	"context"
	"encoding/json"
)

// Role of a message in the conversation sent to a model.
type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
)

// ToolCall is a request from the model to run a tool.
type ToolCall struct {
	ID   string
	Name string
	Args json.RawMessage
	// Extra carries a provider's opaque value that must be sent back with the call (Gemini's thought signature).
	Extra string
}

// ToolResult answers a ToolCall.
type ToolResult struct {
	CallID  string
	Name    string
	Content string
	IsError bool
}

// Message is one turn. An assistant turn may carry tool calls; the following user turn carries their results.
type Message struct {
	Role        Role
	Text        string
	ToolCalls   []ToolCall
	ToolResults []ToolResult
}

// ToolDef describes a tool to the model. Schema is a JSON Schema object.
type ToolDef struct {
	Name        string
	Description string
	Schema      map[string]any
}

// ChatRequest is one call to a provider.
type ChatRequest struct {
	Model     string
	System    string
	Messages  []Message
	Tools     []ToolDef
	MaxTokens int
}

// Usage is the tokens a call used. When a provider reports none it is estimated, so the daily cap still works.
type Usage struct {
	In, Out   int
	Estimated bool
}

// EventKind tells what an Event carries.
type EventKind int

const (
	EventText EventKind = iota
	EventToolCall
	EventUsage
)

// Event is one piece of a streamed answer.
type Event struct {
	Kind  EventKind
	Text  string
	Call  *ToolCall
	Usage Usage
}

// Provider is one AI provider's wire format.
type Provider interface {
	// Stream sends the conversation and emits text, complete tool calls and the usage as they arrive. It returns when the
	// answer is complete; cancelling ctx or returning an error from emit stops the upstream request.
	Stream(ctx context.Context, req ChatRequest, emit func(Event) error) error
	// Models lists the model ids the key can use; nil when the provider offers no list.
	Models(ctx context.Context) ([]string, error)
}

// estimateTokens is a rough count (about four characters a token) for providers that report no usage.
func estimateTokens(s string) int { return (len(s) + 3) / 4 }
