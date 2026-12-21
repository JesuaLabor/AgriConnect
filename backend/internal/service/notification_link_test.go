package service

import (
	"errors"
	"testing"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
)

// The phone's Orders tab counts and clears only the notifications that open its own orders page.
func TestUnreadCountAndClearByLink(t *testing.T) {
	e := newAuditEnv(t)
	repo := repository.NewNotificationRepository(e.db)
	svc := NewNotificationService(repo)
	me, other := e.approve(e.farmerA), e.approve(e.farmerB)
	for _, l := range []string{"/produce/orders", "/produce/orders", "/supply/orders", ""} {
		if err := svc.CreateNotification(e.ctx, me.ID, "t", "m", models.NotifTypeOrderStatus, l); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.CreateNotification(e.ctx, other.ID, "t", "m", models.NotifTypeOrderStatus, "/produce/orders"); err != nil {
		t.Fatal(err)
	}
	id := me.ID.Hex()
	count := func(link string) int {
		t.Helper()
		n, err := svc.GetUnreadCount(e.ctx, id, link)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if count("/produce/orders") != 2 || count("/supply/orders") != 1 || count("") != 4 {
		t.Fatalf("counts %d %d %d", count("/produce/orders"), count("/supply/orders"), count(""))
	}
	if err := svc.MarkAllAsRead(e.ctx, id, "/produce/orders"); err != nil {
		t.Fatal(err)
	}
	if count("/produce/orders") != 0 || count("/supply/orders") != 1 || count("") != 2 {
		t.Fatal("clearing one page touched another")
	}
	if n, _ := svc.GetUnreadCount(e.ctx, other.ID.Hex(), "/produce/orders"); n != 1 {
		t.Fatalf("another person's notification was cleared: %d", n)
	}
	for _, bad := range []string{"/messages", "/produce/orders?x", "*"} {
		if _, err := svc.GetUnreadCount(e.ctx, id, bad); !errors.Is(err, ErrBadNotificationLink) {
			t.Errorf("count %q: %v", bad, err)
		}
		if err := svc.MarkAllAsRead(e.ctx, id, bad); !errors.Is(err, ErrBadNotificationLink) {
			t.Errorf("clear %q: %v", bad, err)
		}
	}
}
