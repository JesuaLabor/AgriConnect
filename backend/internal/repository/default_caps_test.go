package repository_test

import (
	"context"
	"testing"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"github.com/agriconnect/backend/internal/testdb"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// A list called without a limit is still bounded: marketplace lists hold MaxUnpaged items, a comment thread MaxComments.
func TestListsWithoutALimitAreCapped(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	produce, supply, comm := repository.NewProduceRepository(db), repository.NewSupplyRepository(db), repository.NewCommunityRepository(db)
	n := repository.MaxUnpaged + 3
	for i := 0; i < n; i++ {
		if err := produce.CreateListing(ctx, &models.ProduceListing{CropName: "Rice", Status: models.ListingAvailable}); err != nil {
			t.Fatal(err)
		}
		if err := supply.CreateProduct(ctx, &models.SupplyProduct{Name: "Seed"}); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := produce.ListListings(ctx, repository.ProduceFilter{}); err != nil || len(got) != repository.MaxUnpaged {
		t.Errorf("listings: %d, %v", len(got), err)
	}
	if got, err := supply.ListProducts(ctx, repository.SupplyFilter{}); err != nil || len(got) != repository.MaxUnpaged {
		t.Errorf("products: %d, %v", len(got), err)
	}
	// an explicit smaller limit still wins, and a page can be asked for
	if got, _ := produce.ListListings(ctx, repository.ProduceFilter{Page: repository.Page{Limit: 5}}); len(got) != 5 {
		t.Errorf("limit 5: %d", len(got))
	}

	postID := bson.NewObjectID()
	for i := 0; i < repository.MaxComments+3; i++ {
		if err := comm.CreateComment(ctx, &models.Comment{PostID: postID, Body: "c"}); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := comm.ListCommentsByPost(ctx, postID); err != nil || len(got) != repository.MaxComments {
		t.Errorf("comments: %d, %v", len(got), err)
	}
}
