package service

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/privatefile"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func (f *farmEnv) withFiles() *PrivateFileService {
	privatefile.SetKey("a-test-secret-a-test-secret-a-test-secret")
	p := NewPrivateFileService(repository.NewPrivateFileRepository(f.db), testRing(f.t))
	f.svc.SetFiles(p)
	return p
}

func (f *farmEnv) file(p *PrivateFileService, owner *models.User, kind, ct string) string {
	f.t.Helper()
	a, err := p.Save(f.ctx, owner.ID, kind, ct, []byte("evidence-bytes-for-"+owner.ID.Hex()))
	if err != nil {
		f.t.Fatal(err)
	}
	return a
}

func refs(urls ...string) *[]models.EvidenceRef {
	out := make([]models.EvidenceRef, 0, len(urls))
	for i, u := range urls {
		out = append(out, models.EvidenceRef{URL: u, Name: "file" + string(rune('a'+i)) + ".pdf"})
	}
	return &out
}

func TestEvidenceIsAttachedOnlyFromTheFarmersOwnUploadsForThisPurpose(t *testing.T) {
	f := newFarmEnv(t)
	p := f.withFiles()
	mine := f.file(p, f.farmer, KindFarmEvidence, "application/pdf")
	photo := f.file(p, f.farmer, KindFarmEvidence, "image/png")
	theirs := f.file(p, f.other, KindFarmEvidence, "application/pdf")
	qr := f.file(p, f.farmer, KindPaymentQR, "image/png")
	req := func(e *[]models.EvidenceRef) models.FarmRequest {
		return models.FarmRequest{Name: "Plot", Ring: ringAt(0, 0, 100), Evidence: e}
	}
	me := f.farmer.ID.Hex()
	for name, e := range map[string]*[]models.EvidenceRef{
		"another farmer's file": refs(theirs), "a payment picture": refs(qr), "an unknown address": refs("/api/files/" + bson.NewObjectID().Hex()),
		"a public address": refs("/uploads/x.png"), "the same file twice": refs(mine, mine), "six different files": refs(mine, photo, f.file(p, f.farmer, KindFarmEvidence, "image/png"), f.file(p, f.farmer, KindFarmEvidence, "image/png"), f.file(p, f.farmer, KindFarmEvidence, "image/png"), f.file(p, f.farmer, KindFarmEvidence, "image/png")),
	} {
		if _, err := f.svc.Create(f.ctx, me, req(e)); err == nil {
			t.Errorf("%s was accepted", name)
		} else if !isFarmInvalid(err, "") {
			t.Errorf("%s: %v", name, err)
		}
	}
	five := []string{mine, photo}
	for i := 0; i < 3; i++ {
		five = append(five, f.file(p, f.farmer, KindFarmEvidence, "image/png"))
	}
	if _, err := f.svc.Create(f.ctx, me, req(refs(five...))); err != nil {
		t.Errorf("exactly five files must be accepted: %v", err)
	}
	farm, err := f.svc.Create(f.ctx, me, req(&[]models.EvidenceRef{{URL: privatefile.Sign(mine), Name: "  ../../etc/<b>title</b>.pdf "}, {URL: photo, Name: ""}}))
	if err != nil || len(farm.Evidence) != 2 {
		t.Fatalf("%+v %v", farm, err)
	}
	if farm.Evidence[0].Kind != models.EvidenceDocument || farm.Evidence[1].Kind != models.EvidencePhoto || farm.Evidence[0].URL != mine {
		t.Errorf("kinds/addresses: %+v", farm.Evidence)
	}
	if farm.Evidence[0].Name != "b.pdf" || farm.Evidence[1].Name != "file" {
		t.Errorf("names are plain display text: %q %q", farm.Evidence[0].Name, farm.Evidence[1].Name)
	}
	// the owner's answer carries signed links; so does the team's; the stored address does not
	mj, _ := json.Marshal(farm)
	if !strings.Contains(string(mj), "sig=") || !strings.Contains(string(mj), mine) {
		t.Errorf("owner JSON: %s", mj)
	}
	f.submit(f.farmer, farm)
	tf, err := f.svc.TeamGet(f.ctx, f.staffA.ID.Hex(), farm.ID.Hex())
	if err != nil {
		t.Fatal(err)
	}
	tj, _ := json.Marshal(tf)
	if !strings.Contains(string(tj), "sig=") {
		t.Errorf("team JSON: %s", tj)
	}
	if ct, _, err := p.Open(f.ctx, strings.TrimPrefix(mine, privatefile.Prefix)); err != nil || ct != "application/pdf" {
		t.Errorf("the file must still open: %v", err)
	}
}

func TestEvidenceChangesDeleteTheDetachedFilesAndAreAuditedByCountOnly(t *testing.T) {
	f := newFarmEnv(t)
	p := f.withFiles()
	a, b := f.file(p, f.farmer, KindFarmEvidence, "application/pdf"), f.file(p, f.farmer, KindFarmEvidence, "image/png")
	me := f.farmer.ID.Hex()
	farm, err := f.svc.Create(f.ctx, me, models.FarmRequest{Name: "Plot", Ring: ringAt(0, 0, 100), Evidence: refs(a, b)})
	if err != nil {
		t.Fatal(err)
	}
	gone := func(addr string) bool {
		_, _, err := p.Open(f.ctx, strings.TrimPrefix(addr, privatefile.Prefix))
		return errors.Is(err, repository.ErrPrivateFileNotFound)
	}
	// leaving evidence out keeps the files
	if got, err := f.svc.Update(f.ctx, me, farm.ID.Hex(), models.FarmRequest{Name: "Renamed", Ring: ringAt(0, 0, 100)}); err != nil || len(got.Evidence) != 2 || gone(a) {
		t.Fatalf("an update without evidence changed it: %+v %v", got, err)
	}
	// naming only one removes the other, and deletes its file
	got, err := f.svc.Update(f.ctx, me, farm.ID.Hex(), models.FarmRequest{Name: "Renamed", Ring: ringAt(0, 0, 100), Evidence: refs(a)})
	if err != nil || len(got.Evidence) != 1 || !gone(b) || gone(a) {
		t.Fatalf("detach: %+v %v", got, err)
	}
	// an empty list removes everything
	if got, err = f.svc.Update(f.ctx, me, farm.ID.Hex(), models.FarmRequest{Name: "Renamed", Ring: ringAt(0, 0, 100), Evidence: refs()}); err != nil || len(got.Evidence) != 0 || !gone(a) {
		t.Fatalf("clear: %+v %v", got, err)
	}
	// the audit trail has counts, never a file name or address
	cur, _ := f.db.Collection("audit_logs").Find(f.ctx, bson.M{"action": models.AuditFarmUpdate})
	var entries []bson.M
	_ = cur.All(f.ctx, &entries)
	blob, _ := json.Marshal(entries)
	if !strings.Contains(string(blob), "files") || strings.Contains(string(blob), ".pdf") || strings.Contains(string(blob), strings.TrimPrefix(a, privatefile.Prefix)) {
		t.Errorf("audit: %s", blob)
	}
}

func TestEvidenceRulesFollowTheFarmStatusAndGoWithTheFarm(t *testing.T) {
	f := newFarmEnv(t)
	p := f.withFiles()
	a := f.file(p, f.farmer, KindFarmEvidence, "application/pdf")
	me := f.farmer.ID.Hex()
	farm, _ := f.svc.Create(f.ctx, me, models.FarmRequest{Name: "Plot", Ring: ringAt(0, 0, 100)})
	farm = f.submit(f.farmer, farm)
	if _, err := f.svc.Update(f.ctx, me, farm.ID.Hex(), models.FarmRequest{Name: "Plot", Ring: ringAt(0, 0, 100), Evidence: refs(a)}); !errors.Is(err, ErrFarmChanged) {
		t.Errorf("attaching while the team has the farm: %v", err)
	}
	f.decide(farm, models.FarmVerified, f.staffA)
	got, err := f.svc.Update(f.ctx, me, farm.ID.Hex(), models.FarmRequest{Name: "Plot", Ring: ringAt(0, 0, 100), Evidence: refs(a)})
	if err != nil || got.Status != models.FarmVerified || len(got.Evidence) != 1 {
		t.Fatalf("a verified farm may gain evidence and stays verified: %+v %v", got, err)
	}
	// withdrawn by the team, the farm may be deleted and its files go with it
	cur, _ := f.repo.GetByFarmer(f.ctx, f.farmer.ID, farm.ID)
	if _, err := f.svc.Revoke(f.ctx, f.staffA.ID.Hex(), farm.ID.Hex(), cur.Version, "not enough proof"); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Delete(f.ctx, me, farm.ID.Hex()); err != nil {
		t.Fatal(err)
	}
	if _, _, err := p.Open(f.ctx, strings.TrimPrefix(a, privatefile.Prefix)); !errors.Is(err, repository.ErrPrivateFileNotFound) {
		t.Errorf("the file outlived its farm: %v", err)
	}
}

func TestDeletingAFileNeverRemovesSomeoneElsesFile(t *testing.T) {
	f := newFarmEnv(t)
	p := f.withFiles()
	theirs := f.file(p, f.other, KindFarmEvidence, "application/pdf")
	if err := p.Delete(f.ctx, f.farmer.ID, theirs); err != nil {
		t.Fatal(err)
	}
	if _, _, err := p.Open(f.ctx, strings.TrimPrefix(theirs, privatefile.Prefix)); err != nil {
		t.Errorf("a farmer deleted another farmer's file: %v", err)
	}
	if err := p.Delete(f.ctx, f.other.ID, theirs); err != nil {
		t.Fatal(err)
	}
	if _, _, err := p.Open(f.ctx, strings.TrimPrefix(theirs, privatefile.Prefix)); err == nil {
		t.Error("the owner's own delete did nothing")
	}
}
