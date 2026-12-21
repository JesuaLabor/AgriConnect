package repository_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"github.com/agriconnect/backend/internal/testdb"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// The review queue is newest first, a page ends where `before` says, a limit past MaxPage is capped by PageFrom, and another tenant sees nothing.
func TestApplicationQueuePages(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewProgramRepository(testdb.New(t))
	prog := bson.NewObjectID()
	var ids []bson.ObjectID // oldest first
	for i := 0; i < 5; i++ {
		app := &models.ProgramApplication{ProgramID: prog, FarmerID: bson.NewObjectID(), TenantID: tenA, Status: models.ApplicationStatusSubmitted}
		if err := repo.CreateApplication(ctx, app); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, app.ID)
		time.Sleep(5 * time.Millisecond)
	}
	list := func(sc repository.Scope, p repository.Page) []models.ProgramApplication {
		out, err := repo.ListApplicationsByProgram(ctx, sc, prog, p)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	a := repository.ScopeOf(staffA)
	first := list(a, repository.Page{Limit: 2})
	if len(first) != 2 || first[0].ID != ids[4] || first[1].ID != ids[3] {
		t.Fatalf("first page not newest first: %v", first)
	}
	next := list(a, repository.Page{Limit: 2, Before: first[1].ID.Hex()})
	if len(next) != 2 || next[0].ID != ids[2] || next[1].ID != ids[1] {
		t.Fatalf("second page wrong: %v", next)
	}
	if last := list(a, repository.Page{Limit: 2, Before: next[1].ID.Hex()}); len(last) != 1 || last[0].ID != ids[0] {
		t.Fatalf("last page wrong: %v", last)
	}
	if all := list(a, repository.Page{}); len(all) != 5 {
		t.Errorf("no limit: %d", len(all))
	}
	if got := repository.PageFrom("5000", "").Limit; got != repository.MaxPage {
		t.Errorf("limit not capped: %d", got)
	}
	if _, err := repo.ListApplicationsByProgram(ctx, a, prog, repository.Page{Before: "nope"}); !errors.Is(err, repository.ErrBadCursor) {
		t.Errorf("bad cursor: %v", err)
	}
	if got := list(repository.ScopeOf(staffB), repository.Page{Limit: 2}); len(got) != 0 {
		t.Error("another tenant read a page")
	}
	// another tenant's application id is no cursor for this tenant (it must not even reveal that the id exists)
	otherProg := bson.NewObjectID()
	other := &models.ProgramApplication{ProgramID: otherProg, FarmerID: bson.NewObjectID(), TenantID: tenB, Status: models.ApplicationStatusSubmitted}
	if err := repo.CreateApplication(ctx, other); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ListApplicationsByProgram(ctx, a, prog, repository.Page{Limit: 2, Before: other.ID.Hex()}); !errors.Is(err, repository.ErrBadCursor) {
		t.Errorf("a cursor from another tenant: %v", err)
	}
	if _, err := repo.ListApplicationsByProgram(ctx, repository.ScopeOf(staffB), prog, repository.Page{Before: first[1].ID.Hex()}); !errors.Is(err, repository.ErrBadCursor) {
		t.Errorf("tenant B with tenant A's cursor: %v", err)
	}
}
