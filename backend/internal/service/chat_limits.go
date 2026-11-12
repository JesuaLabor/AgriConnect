package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/agriconnect/backend/internal/models"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// Errors a client may show to the person as they are.
var (
	ErrMessageEmpty    = errors.New("write a message first")
	ErrMessageTooLong  = fmt.Errorf("a message can have at most %d characters", models.MaxChatMessageChars)
	ErrChatTooFast     = errors.New("you are sending messages too fast, please wait a moment")
	ErrTooManyNewChats = errors.New("you have started many new conversations today, please try again later")
)

// Counter counts hits per key in fixed windows; the shared store behind the HTTP rate limits (MongoDB `login_attempts`, or Redis in front of
// it when several API copies run) satisfies it.
type Counter interface {
	Fail(ctx context.Context, key string, window time.Duration, now time.Time) (int, error)
}

// ChatLimits are the per-person limits on chat. They stop one account from flooding people with messages or with new conversations (every
// new conversation notifies the other person). Fixed windows: a person can spend a window's allowance right before it ends and again right
// after, so these are a ceiling on abuse, not an exact rate.
type ChatLimits struct {
	MessagesPerMinute   int // messages sent in a minute, in any conversations
	NewChatsPerDay      int // conversations a member starts with people they have never talked to, in 24 hours
	NewChatsPerDayStaff int // the same for the Platform Admin, municipal admins and staff, who legitimately reach many members
}

// DefaultChatLimits is generous for people and tight for a flood.
func DefaultChatLimits() ChatLimits {
	return ChatLimits{MessagesPerMinute: 30, NewChatsPerDay: 20, NewChatsPerDayStaff: 200}
}

// SetLimits turns the per-person limits on. Without a counter (tests that do not care) nothing is limited; if the counter fails the
// limit is skipped and logged, because a counting problem must never stop people from talking.
func (s *ChatService) SetLimits(c Counter, l ChatLimits) {
	s.counter, s.limits = c, l
}

// Kinds of limit, as counted by SetOnLimited (fixed words: they become a metrics label).
const (
	LimitMessagesPerMinute = "messages_per_minute"
	LimitNewConversations  = "new_conversations"
)

// SetOnLimited registers a function called each time a limit refuses a request (kind is one of the Limit* words, nothing else).
func (s *ChatService) SetOnLimited(f func(kind string)) { s.onLimited = f }

// cleanContent trims a message and checks it: not empty (unless a product card goes with it), at most MaxChatMessageChars characters.
func cleanContent(content string, hasCard bool) (string, error) {
	content = strings.TrimSpace(content)
	if content == "" && !hasCard {
		return "", ErrMessageEmpty
	}
	if utf8.RuneCountInString(content) > models.MaxChatMessageChars {
		return "", ErrMessageTooLong
	}
	return content, nil
}

// allow counts one hit against key and reports whether the person is still within max in this window.
func (s *ChatService) allow(ctx context.Context, key, kind string, window time.Duration, max int, tooMany error) error {
	if s.counter == nil || max <= 0 {
		return nil
	}
	n, err := s.counter.Fail(ctx, key, window, time.Now())
	if err != nil {
		log.Printf("⚠️  chat limit counter: %v", err)
		return nil
	}
	if n > max {
		if s.onLimited != nil {
			s.onLimited(kind)
		}
		return tooMany
	}
	return nil
}

// allowSend counts one message sent by the person.
func (s *ChatService) allowSend(ctx context.Context, sender bson.ObjectID) error {
	return s.allow(ctx, "chat:msg:"+sender.Hex(), LimitMessagesPerMinute, time.Minute, s.limits.MessagesPerMinute, ErrChatTooFast)
}

// allowNewConversation counts one new conversation started by the person.
func (s *ChatService) allowNewConversation(ctx context.Context, sender *models.User) error {
	max := s.limits.NewChatsPerDay
	if isGovernanceRole(sender.Role) {
		max = s.limits.NewChatsPerDayStaff
	}
	return s.allow(ctx, "chat:new:"+sender.ID.Hex(), LimitNewConversations, 24*time.Hour, max, ErrTooManyNewChats)
}
