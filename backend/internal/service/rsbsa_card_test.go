package service

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/privatefile"
	"github.com/agriconnect/backend/internal/repository"
)

func TestRSBSACardMustBeTheApplicantsOwnPrivateUploadAndLeavesSignedToTheirReviewersOnly(t *testing.T) {
	f := newFarmEnv(t)
	privatefile.SetKey("a-test-secret-a-test-secret-a-test-secret")
	priv := NewPrivateFileService(repository.NewPrivateFileRepository(f.db), testRing(t))
	f.prog.SetPrivateFiles(priv)
	p := f.program(false)
	png := append([]byte("\x89PNG\r\n\x1a\n"), []byte("rsbsa-card-bytes")...)
	card, err := priv.Save(f.ctx, f.farmer.ID, KindRSBSACard, "image/png", png)
	if err != nil {
		t.Fatal(err)
	}
	proof, _ := priv.Save(f.ctx, f.farmer.ID, KindPaymentProof, "image/png", png)
	othersCard, _ := priv.Save(f.ctx, f.other.ID, KindRSBSACard, "image/png", png)
	apply := func(docs ...string) (*models.ProgramApplication, error) {
		return f.prog.SubmitApplication(f.ctx, f.farmer.ID.Hex(), p.ID.Hex(), models.SubmitApplicationRequest{FarmSizeHectares: 1, CropsGrown: []string{"rice"}, SubmittedDocs: docs})
	}
	for name, d := range map[string]string{
		"a public upload":     "/uploads/card.png",
		"an outside address":  "https://evil.example/card.png",
		"an embedded picture": "data:image/png;base64,iVBORw0KGgo=",
	} {
		if _, err := apply("RSBSA Card", d); !errors.Is(err, ErrBadUploadURL) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := apply(strings.Repeat("x", 2000)); !errors.Is(err, ErrDocTooLong) {
		t.Errorf("a huge note: %v", err)
	}
	if _, err := apply(make([]string, 11)...); !errors.Is(err, ErrTooManyDocs) {
		t.Errorf("11 documents: %v", err)
	}
	if _, err := apply(proof); !errors.Is(err, ErrPrivateFile) {
		t.Errorf("a payment proof used as an RSBSA card: %v", err)
	}
	if _, err := apply(othersCard); !errors.Is(err, ErrPrivateFile) {
		t.Errorf("another farmer's card: %v", err)
	}
	if _, err := apply(card, card); !errors.Is(err, ErrOneRSBSACard) {
		t.Error("two cards were accepted")
	}
	app, err := apply("RSBSA Card / Stub Photo", privatefile.Sign(card), "Farmer Remarks: hello")
	if err != nil || app.SubmittedDocs[1] != card {
		t.Fatalf("the owner's card: %+v %v (the signature must be dropped before storing)", app, err)
	}
	// the owner and the municipality's reviewers get a signed link; another municipality's reviewer gets nothing
	body, _ := json.Marshal(app)
	if !strings.Contains(string(body), card+"?") {
		t.Errorf("the answer carries no signed link: %s", body)
	}
	apps, err := f.prog.ListApplicationsByProgram(f.ctx, f.staffA.ID.Hex(), p.ID.Hex())
	if err != nil || len(apps) != 1 {
		t.Fatalf("reviewer: %v %v", apps, err)
	}
	if body, _ = json.Marshal(apps[0]); !strings.Contains(string(body), card+"?exp=") {
		t.Errorf("the reviewer got no signed link: %s", body)
	}
	// the Platform Admin gets a note, never a link
	sa, err := f.prog.ListApplicationsByProgram(f.ctx, f.super.ID.Hex(), p.ID.Hex())
	if err != nil || len(sa) != 1 {
		t.Fatalf("platform admin: %v %v", sa, err)
	}
	if body, _ = json.Marshal(sa[0]); strings.Contains(string(body), "/api/files") || sa[0].SubmittedDocs[1] != "RSBSA card attached" {
		t.Errorf("the Platform Admin must get the placeholder only: %s", body)
	}
	if got, err := f.prog.ListApplicationsByProgram(f.ctx, f.staffB.ID.Hex(), p.ID.Hex()); err == nil || len(got) != 0 {
		t.Errorf("another municipality's reviewer: %v %v", got, err)
	}
}
