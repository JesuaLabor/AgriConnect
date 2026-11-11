package service

import (
	"errors"
	"fmt"
	"testing"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
)

// The feed is paged in the database query: blocked people never take a slot, pages do not repeat or skip, and a feed without a limit is capped.
func TestFeedPaging(t *testing.T) {
	e := newProfEnv(t)
	viewer := e.member("v@x.com", "Vi", models.RoleFarmer, e.tenantA)
	good := e.member("g@x.com", "Gus", models.RoleFarmer, e.tenantA)
	pest := e.member("p@x.com", "Pia", models.RoleBuyer, e.tenantB)
	post := func(u *models.User, i int) {
		if _, err := e.comm.CreatePost(e.ctx, u.ID.Hex(), models.CreatePostRequest{Title: fmt.Sprint("t", i), Body: fmt.Sprint("b", i), Category: "general"}); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 7; i++ {
		post(good, i)
		post(pest, i) // interleaved, newest are the pest's
	}
	if err := e.svc.Block(e.ctx, viewer.ID.Hex(), pest.ID.Hex()); err != nil {
		t.Fatal(err)
	}

	seen := map[string]bool{}
	before := ""
	for page := 0; page < 3; page++ {
		got, err := e.comm.ListPostsFor(e.ctx, "", viewer.ID.Hex(), false, repository.Page{Limit: 3, Before: before})
		if err != nil {
			t.Fatal(err)
		}
		want := 3
		if page == 2 {
			want = 1 // 7 visible posts: 3 + 3 + 1
		}
		if len(got) != want {
			t.Fatalf("page %d holds %d, want %d (blocked posts must not use up a page)", page, len(got), want)
		}
		for _, p := range got {
			if p.AuthorID == pest.ID || seen[p.ID.Hex()] {
				t.Fatalf("page %d: blocked author or repeated post %s", page, p.ID.Hex())
			}
			seen[p.ID.Hex()] = true
		}
		before = got[len(got)-1].ID.Hex()
	}
	if len(seen) != 7 {
		t.Errorf("saw %d posts, want 7", len(seen))
	}
	if _, err := e.comm.ListPostsFor(e.ctx, "", viewer.ID.Hex(), false, repository.Page{Limit: 3, Before: "nope"}); !errors.Is(err, repository.ErrBadCursor) {
		t.Errorf("bad cursor: %v", err)
	}
	// following with nobody followed is an empty feed, not everyone's
	if got, err := e.comm.ListPostsFor(e.ctx, "", viewer.ID.Hex(), true, repository.Page{}); err != nil || len(got) != 0 {
		t.Errorf("following nobody: %v %d", err, len(got))
	}
}

func TestFeedWithoutLimitIsCapped(t *testing.T) {
	e := newProfEnv(t)
	u := e.member("m@x.com", "Mo", models.RoleFarmer, e.tenantA)
	for i := 0; i < repository.MaxPage+5; i++ {
		if _, err := e.comm.CreatePost(e.ctx, u.ID.Hex(), models.CreatePostRequest{Title: fmt.Sprint("t", i), Body: "b", Category: "general"}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := e.comm.ListPostsFor(e.ctx, "", "", false, repository.Page{})
	if err != nil || len(got) != repository.MaxPage {
		t.Fatalf("no limit: %d posts, %v", len(got), err)
	}
	if got, _ := e.comm.ListPostsFor(e.ctx, "", "", false, repository.Page{Limit: 100000}); len(got) > repository.MaxPage {
		t.Errorf("a huge limit passed the cap: %d", len(got))
	}
}
