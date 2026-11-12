package service

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
)

// memCounter is a deterministic counter: it counts every hit of a key (the window is ignored) and can be made to fail.
type memCounter struct {
	mu   sync.Mutex
	n    map[string]int
	fail bool
}

func (c *memCounter) Fail(_ context.Context, key string, _ time.Duration, _ time.Time) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.fail {
		return 0, errors.New("store down")
	}
	if c.n == nil {
		c.n = map[string]int{}
	}
	c.n[key]++
	return c.n[key], nil
}

func chatEnv(t *testing.T) (*profEnv, *models.User, *models.User) {
	e := newProfEnv(t)
	a := e.member("chat-a@x.com", "Ann", models.RoleFarmer, e.tenantA)
	b := e.member("chat-b@x.com", "Ben", models.RoleBuyer, e.tenantA)
	return e, a, b
}

func openChat(t *testing.T, e *profEnv, from, to *models.User, first string) *models.Conversation {
	t.Helper()
	conv, err := e.chat.FindOrCreateConversation(e.ctx, from.ID.Hex(), to.ID.Hex(), nil, first)
	if err != nil {
		t.Fatalf("open %s -> %s: %v", from.Email, to.Email, err)
	}
	return conv
}

func TestChatMessageTextIsChecked(t *testing.T) {
	e, a, b := chatEnv(t)
	conv := openChat(t, e, a, b, "")
	send := func(text string, card *models.ProductCard) (*models.ChatMessage, error) {
		return e.chat.SendMessage(e.ctx, conv.ID.Hex(), a.ID.Hex(), text, card)
	}
	for _, empty := range []string{"", "   ", "\n\t "} {
		if _, err := send(empty, nil); !errors.Is(err, ErrMessageEmpty) {
			t.Errorf("%q: %v, want ErrMessageEmpty", empty, err)
		}
	}
	if _, err := send(strings.Repeat("a", models.MaxChatMessageChars), nil); err != nil {
		t.Errorf("exactly the limit: %v", err)
	}
	if _, err := send(strings.Repeat("a", models.MaxChatMessageChars+1), nil); !errors.Is(err, ErrMessageTooLong) {
		t.Errorf("one over the limit: %v", err)
	}
	// characters, not bytes: 2,000 letters with accents are 4,000 bytes
	if _, err := send(strings.Repeat("é", models.MaxChatMessageChars), nil); err != nil {
		t.Errorf("multi-byte text at the limit: %v", err)
	}
	if _, err := send(strings.Repeat("é", models.MaxChatMessageChars+1), nil); !errors.Is(err, ErrMessageTooLong) {
		t.Errorf("multi-byte text over the limit: %v", err)
	}
	if m, err := send("  hello  ", nil); err != nil || m.Content != "hello" {
		t.Errorf("trimmed: %+v %v", m, err)
	}
	// a product card alone is a message
	if _, err := send("", &models.ProductCard{Type: models.ChatContextProduce, Title: "Corn"}); err != nil {
		t.Errorf("card without text: %v", err)
	}
}

func TestChatFirstMessageIsCheckedBeforeAnythingIsCreated(t *testing.T) {
	e, a, b := chatEnv(t)
	if _, err := e.chat.FindOrCreateConversation(e.ctx, a.ID.Hex(), b.ID.Hex(), nil, strings.Repeat("x", models.MaxChatMessageChars+1)); !errors.Is(err, ErrMessageTooLong) {
		t.Fatalf("long first message: %v", err)
	}
	if list, _ := e.chat.ListConversations(e.ctx, a.ID.Hex()); len(list) != 0 {
		t.Errorf("a refused first message left %d conversation(s) behind", len(list))
	}
}

func TestChatMessagesPerMinuteAreLimitedPerPerson(t *testing.T) {
	e, a, b := chatEnv(t)
	e.chat.SetLimits(&memCounter{}, ChatLimits{MessagesPerMinute: 3, NewChatsPerDay: 100, NewChatsPerDayStaff: 100})
	conv := openChat(t, e, a, b, "")
	for i := 0; i < 3; i++ {
		if _, err := e.chat.SendMessage(e.ctx, conv.ID.Hex(), a.ID.Hex(), "hi", nil); err != nil {
			t.Fatalf("message %d: %v", i+1, err)
		}
	}
	if _, err := e.chat.SendMessage(e.ctx, conv.ID.Hex(), a.ID.Hex(), "one too many", nil); !errors.Is(err, ErrChatTooFast) {
		t.Fatalf("fourth message: %v", err)
	}
	// the other person is not slowed down by it, and the refused message was not stored
	if _, err := e.chat.SendMessage(e.ctx, conv.ID.Hex(), b.ID.Hex(), "I am here", nil); err != nil {
		t.Errorf("the other person's reply: %v", err)
	}
	msgs, err := e.chat.ListMessages(e.ctx, conv.ID.Hex(), a.ID.Hex())
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 4 {
		t.Errorf("stored %d messages, want 4 (3 from Ann, 1 from Ben)", len(msgs))
	}
}

func TestChatNewConversationsPerDayAreLimitedAndExistingOnesAreNot(t *testing.T) {
	e, a, b := chatEnv(t)
	c := e.member("chat-c@x.com", "Cy", models.RoleSupplier, e.tenantA)
	d := e.member("chat-d@x.com", "Di", models.RoleFarmer, e.tenantA)
	e.chat.SetLimits(&memCounter{}, ChatLimits{MessagesPerMinute: 100, NewChatsPerDay: 2, NewChatsPerDayStaff: 3})
	openChat(t, e, a, b, "hello")
	openChat(t, e, a, c, "hello")
	if _, err := e.chat.FindOrCreateConversation(e.ctx, a.ID.Hex(), d.ID.Hex(), nil, "hello"); !errors.Is(err, ErrTooManyNewChats) {
		t.Fatalf("third new conversation: %v", err)
	}
	if list, _ := e.chat.ListConversations(e.ctx, d.ID.Hex()); len(list) != 0 {
		t.Error("a refused new conversation was created anyway")
	}
	// opening a conversation that already exists is never limited, however often
	for i := 0; i < 5; i++ {
		openChat(t, e, a, b, "")
	}
	// the other side of an existing conversation is not "starting" one either
	openChat(t, e, b, a, "")
	// staff have their own, higher allowance
	for _, other := range []*models.User{a, b, c} {
		openChat(t, e, e.staffA, other, "hello")
	}
	if _, err := e.chat.FindOrCreateConversation(e.ctx, e.staffA.ID.Hex(), d.ID.Hex(), nil, "hello"); !errors.Is(err, ErrTooManyNewChats) {
		t.Errorf("staff's fourth new conversation: %v", err)
	}
}

// A request that is refused (new-conversation limit) must not use up the per-minute allowance, and the first message counts as a message.
func TestRefusedChatRequestsCostNothingAndFirstMessageCounts(t *testing.T) {
	e, a, b := chatEnv(t)
	c := e.member("chat-c2@x.com", "Cy", models.RoleSupplier, e.tenantA)
	e.chat.SetLimits(&memCounter{}, ChatLimits{MessagesPerMinute: 2, NewChatsPerDay: 1, NewChatsPerDayStaff: 1})
	conv := openChat(t, e, a, b, "first") // message 1 of 2
	if _, err := e.chat.FindOrCreateConversation(e.ctx, a.ID.Hex(), c.ID.Hex(), nil, "second person"); !errors.Is(err, ErrTooManyNewChats) {
		t.Fatalf("second new conversation: %v", err)
	}
	if _, err := e.chat.SendMessage(e.ctx, conv.ID.Hex(), a.ID.Hex(), "message 2 of 2", nil); err != nil {
		t.Fatalf("the refused request used up a message: %v", err)
	}
	if _, err := e.chat.SendMessage(e.ctx, conv.ID.Hex(), a.ID.Hex(), "message 3", nil); !errors.Is(err, ErrChatTooFast) {
		t.Fatalf("the first message did not count: %v", err)
	}
	// a request refused for a bad message does not count either
	if _, err := e.chat.SendMessage(e.ctx, conv.ID.Hex(), b.ID.Hex(), "", nil); !errors.Is(err, ErrMessageEmpty) {
		t.Fatal("empty message accepted")
	}
	if _, err := e.chat.SendMessage(e.ctx, conv.ID.Hex(), b.ID.Hex(), "ok", nil); err != nil {
		t.Errorf("an empty message used up Ben's allowance: %v", err)
	}
}

func TestChatLimitsNeverBlockWhenTheCounterIsDown(t *testing.T) {
	e, a, b := chatEnv(t)
	e.chat.SetLimits(&memCounter{fail: true}, ChatLimits{MessagesPerMinute: 1, NewChatsPerDay: 1, NewChatsPerDayStaff: 1})
	conv := openChat(t, e, a, b, "hi")
	for i := 0; i < 3; i++ {
		if _, err := e.chat.SendMessage(e.ctx, conv.ID.Hex(), a.ID.Hex(), "still works", nil); err != nil {
			t.Fatalf("with the counter down: %v", err)
		}
	}
}

// The real shared counter (the one behind the HTTP rate limits) works as the chat limiter too.
func TestChatLimitsWorkWithTheSharedMongoCounter(t *testing.T) {
	e, a, b := chatEnv(t)
	e.chat.SetLimits(repository.NewLoginAttemptRepository(e.db), ChatLimits{MessagesPerMinute: 2, NewChatsPerDay: 100, NewChatsPerDayStaff: 100})
	conv := openChat(t, e, a, b, "")
	for i := 0; i < 2; i++ {
		if _, err := e.chat.SendMessage(e.ctx, conv.ID.Hex(), a.ID.Hex(), "hi", nil); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.chat.SendMessage(e.ctx, conv.ID.Hex(), a.ID.Hex(), "hi", nil); !errors.Is(err, ErrChatTooFast) {
		t.Errorf("third message with the real counter: %v", err)
	}
}
