package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/agriconnect/backend/internal/models"
)

type fakePresence map[string]bool

func (f fakePresence) Online(_ context.Context, ids []string) map[string]bool {
	out := map[string]bool{}
	for _, id := range ids {
		if f[id] {
			out[id] = true
		}
	}
	return out
}

func TestPresenceShowsOnlyWhatMayBeShown(t *testing.T) {
	e := newProfEnv(t)
	me := e.member("me@x.com", "Mia", models.RoleFarmer, e.tenantA)
	on := e.member("on@x.com", "Ona", models.RoleBuyer, e.tenantB)
	off := e.member("off@x.com", "Ofa", models.RoleBuyer, e.tenantB)
	pest := e.member("pest@x.com", "Pete", models.RoleBuyer, e.tenantB)
	suspended := e.mk("susp@x.com", "Sue", models.RoleFarmer, models.StatusSuspended, region, province, "Malaybalay")
	pending := e.mk("pend@x.com", "Pen", models.RoleFarmer, models.StatusPending, region, province, "Malaybalay")

	src := fakePresence{on.ID.Hex(): true, pest.ID.Hex(): true, suspended.ID.Hex(): true, pending.ID.Hex(): true, e.super.ID.Hex(): true}
	svc := NewPresenceService(e.users, e.social, src)
	ids := func(us ...*models.User) []string {
		out := make([]string, len(us))
		for i, u := range us {
			out[i] = u.ID.Hex()
		}
		return out
	}
	ask := func(asked ...string) []string {
		got, err := svc.Online(e.ctx, me.ID.Hex(), asked)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	// an online member shows, an offline one does not; the Platform Admin, a suspended and a pending account are never shown
	got := ask(append(ids(on, off, pest, suspended, pending, e.super), on.ID.Hex(), "not-an-id")...) // a repeat and junk are ignored
	if len(got) != 2 || got[0] != min2(on.ID.Hex(), pest.ID.Hex()) {
		t.Fatalf("expected Ona and Pete only, got %v", got)
	}

	// a block, in either direction, hides the person
	if err := e.svc.Block(e.ctx, me.ID.Hex(), pest.ID.Hex()); err != nil {
		t.Fatal(err)
	}
	if got := ask(ids(on, pest)...); len(got) != 1 || got[0] != on.ID.Hex() {
		t.Fatalf("a blocked person was shown: %v", got)
	}
	back, err := svc.Online(e.ctx, pest.ID.Hex(), ids(me))
	if err != nil || len(back) != 0 {
		t.Fatalf("the blocked person saw me: %v %v", back, err)
	}

	// at most 50 people at a time
	many := make([]string, MaxPresenceIDs+1)
	for i := range many {
		many[i] = on.ID.Hex()
	}
	if _, err := svc.Online(e.ctx, me.ID.Hex(), many); !errors.Is(err, ErrTooManyPresenceIDs) {
		t.Errorf("51 people were accepted: %v", err)
	}
	if got := ask(); len(got) != 0 {
		t.Errorf("an empty question returned %v", got)
	}
	if _, err := svc.Online(e.ctx, "junk", ids(on)); err == nil || !strings.Contains(err.Error(), "forbidden") && !errors.Is(err, ErrForbidden) {
		t.Errorf("a bad caller was served: %v", err)
	}
}

func min2(a, b string) string {
	if a < b {
		return a
	}
	return b
}
