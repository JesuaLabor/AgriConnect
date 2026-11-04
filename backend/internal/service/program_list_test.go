package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/scan"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func pdfBytes(size int) []byte {
	b := append([]byte("%PDF-1.4\n"), bytes.Repeat([]byte("x"), size)...)
	return b[:size]
}

func (e *auditEnv) approve(u *models.User) *models.User {
	e.t.Helper()
	if err := e.users.UpdateStatus(e.ctx, u.ID, models.StatusApproved); err != nil {
		e.t.Fatal(err)
	}
	got, _ := e.users.FindByID(e.ctx, u.ID)
	return got
}

func (e *auditEnv) listProgram(creator *models.User, region string) *models.Program {
	e.t.Helper()
	code := ""
	if region != "" {
		code = regionCodeOf("", region) // a region-wide program is published for a region's PSGC code
	}
	p, err := e.prog.CreateProgram(e.ctx, creator.ID.Hex(), models.CreateProgramRequest{Title: "Rice Subsidy", Description: "d", Type: "beneficiary_list", LocationCode: code})
	if err != nil {
		e.t.Fatal(err)
	}
	return p
}

func (e *auditEnv) upload(actor *models.User, p *models.Program, name string, data []byte) (*models.Program, error) {
	return e.prog.UploadList(e.ctx, actor.ID.Hex(), p.ID.Hex(), name, bytes.NewReader(data))
}

func (e *auditEnv) read(u *models.User, p *models.Program) ([]byte, error) {
	_, rc, err := e.prog.OpenList(e.ctx, u.ID.Hex(), p.ID.Hex())
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

func (e *auditEnv) gridFiles() int {
	n, err := e.db.Collection("program_lists.files").CountDocuments(e.ctx, bson.M{})
	if err != nil {
		e.t.Fatal(err)
	}
	return int(n)
}

func TestCreateListProgram(t *testing.T) {
	e := newAuditEnv(t)
	p := e.listProgram(e.staffA, "")
	if p.Type != models.ProgramTypeBeneficiaryList || !p.Deadline.IsZero() || p.EligibilityCriteria == nil || p.RequiredDocuments == nil || p.Municipality != "Malaybalay" {
		t.Errorf("list program: %+v", p)
	}
	if _, err := e.prog.CreateProgram(e.ctx, e.staffA.ID.Hex(), models.CreateProgramRequest{Title: "x", Description: "d", Type: "weird"}); err == nil {
		t.Error("invalid type accepted")
	}
	// Default type keeps the old behaviour, including the 30-day deadline.
	app, err := e.prog.CreateProgram(e.ctx, e.staffA.ID.Hex(), models.CreateProgramRequest{Title: "Training", Description: "d"})
	if err != nil || app.Type != models.ProgramTypeApplication || app.Deadline.IsZero() {
		t.Errorf("application program: %+v err=%v", app, err)
	}
}

func TestListUploadReplaceRemove(t *testing.T) {
	e := newAuditEnv(t)
	farmer := e.approve(e.farmerA)
	p := e.listProgram(e.staffA, "")

	if _, err := e.read(farmer, p); !errors.Is(err, ErrNoList) {
		t.Fatalf("before upload: %v", err)
	}

	first := pdfBytes(3000)
	got, err := e.upload(e.staffA, p, "list v1.pdf", first)
	if err != nil {
		t.Fatal(err)
	}
	if got.ListFile == nil || got.ListFile.Version != 1 || got.ListFile.Size != 3000 || got.ListFile.FileName != "list v1.pdf" || got.ListFile.UploadedBy != e.staffA.ID {
		t.Fatalf("list metadata: %+v", got.ListFile)
	}
	if data, err := e.read(farmer, p); err != nil || !bytes.Equal(data, first) {
		t.Fatalf("downloaded bytes differ (err=%v, len=%d)", err, len(data))
	}
	if e.count(models.AuditListUpload, models.AuditOutcomeSuccess) != 1 || e.gridFiles() != 1 {
		t.Fatal("upload not audited once / file count wrong")
	}
	if e.count(models.AuditListView, models.AuditOutcomeSuccess) != 1 {
		t.Error("opening the list was not audited exactly once")
	}

	second := pdfBytes(5000)
	got, err = e.upload(e.staffA2, p, "list v2.pdf", second) // a colleague of the same town replaces it
	if err != nil {
		t.Fatal(err)
	}
	if got.ListFile.Version != 2 || got.ListFile.FileName != "list v2.pdf" {
		t.Errorf("replaced metadata: %+v", got.ListFile)
	}
	if data, _ := e.read(farmer, p); !bytes.Equal(data, second) {
		t.Error("download after replace does not return the new file")
	}
	if e.gridFiles() != 1 {
		t.Errorf("GridFS files after replace = %d, want 1 (old file must be deleted)", e.gridFiles())
	}
	rep := e.list(e.staffA, models.AuditQuery{Action: models.AuditListReplace})
	if len(rep) != 1 || rep[0].Changes["list"] != [2]string{"list v1.pdf", "list v2.pdf"} || rep[0].ActorID != e.staffA2.ID {
		t.Errorf("replace entry: %+v", rep)
	}

	if err := e.prog.RemoveList(e.ctx, e.staffA.ID.Hex(), p.ID.Hex()); err != nil {
		t.Fatal(err)
	}
	if after, _ := e.prog.GetProgramByID(e.ctx, p.ID.Hex()); after.ListFile != nil {
		t.Error("list metadata not cleared")
	}
	if e.gridFiles() != 0 {
		t.Errorf("GridFS files after remove = %d", e.gridFiles())
	}
	if e.count(models.AuditListRemove, models.AuditOutcomeSuccess) != 1 {
		t.Error("remove not audited")
	}
	if err := e.prog.RemoveList(e.ctx, e.staffA.ID.Hex(), p.ID.Hex()); !errors.Is(err, ErrNoList) {
		t.Errorf("second remove: %v", err)
	}
	if _, err := e.read(farmer, p); !errors.Is(err, ErrNoList) {
		t.Errorf("read after remove: %v", err)
	}
}

func TestListUploadValidation(t *testing.T) {
	e := newAuditEnv(t)
	e.prog.maxListBytes = 2048
	p := e.listProgram(e.staffA, "")

	if _, err := e.upload(e.staffA, p, "fake.pdf", []byte("<?php system($_GET['c']); ?>")); err == nil || err != errNotPDF {
		t.Errorf("text file named .pdf: %v", err)
	}
	if _, err := e.upload(e.staffA, p, "empty.pdf", nil); err != errEmptyFile {
		t.Errorf("empty file: %v", err)
	}
	if _, err := e.upload(e.staffA, p, "big.pdf", pdfBytes(2049)); !errors.Is(err, ErrListTooLarge) {
		t.Errorf("oversize: %v", err)
	}
	if e.gridFiles() != 0 {
		t.Errorf("rejected uploads left %d files in GridFS", e.gridFiles())
	}
	if after, _ := e.prog.GetProgramByID(e.ctx, p.ID.Hex()); after.ListFile != nil {
		t.Error("rejected upload changed the program")
	}
	// Exactly at the limit is fine; names are sanitised.
	got, err := e.upload(e.staffA, p, `..\..\evil dir/re<port>.txt`, pdfBytes(2048))
	if err != nil {
		t.Fatalf("file at the limit: %v", err)
	}
	if got.ListFile.FileName != "re_port_.txt.pdf" {
		t.Errorf("sanitised name = %q", got.ListFile.FileName)
	}
	// A failed replacement keeps the existing list.
	if _, err := e.upload(e.staffA, p, "bad.pdf", []byte("nope")); err == nil {
		t.Fatal("bad replacement accepted")
	}
	if after, _ := e.prog.GetProgramByID(e.ctx, p.ID.Hex()); after.ListFile == nil || after.ListFile.Version != 1 || e.gridFiles() != 1 {
		t.Error("failed replacement damaged the existing list")
	}

	// An application-type program cannot take a list.
	app, _ := e.prog.CreateProgram(e.ctx, e.staffA.ID.Hex(), models.CreateProgramRequest{Title: "Training", Description: "d"})
	if _, err := e.upload(e.staffA, app, "l.pdf", pdfBytes(100)); err != errNotListProgram {
		t.Errorf("list on application program: %v", err)
	}
	for _, id := range []string{"zzz"} {
		if _, err := e.prog.UploadList(e.ctx, e.staffA.ID.Hex(), id, "l.pdf", bytes.NewReader(pdfBytes(10))); err == nil {
			t.Error("bad program id accepted")
		}
	}
}

func TestListAccessControl(t *testing.T) {
	e := newAuditEnv(t)
	farmerA := e.approve(e.farmerA)
	farmerA2 := e.approve(e.place(e.mk("fa2@x.com", "Fran", models.RoleFarmer, models.StatusPending, region, province, "Malaybalay"), e.tenantA, nil))
	farmerOtherProv := e.approve(e.mk("fop@x.com", "Olga", models.RoleFarmer, models.StatusPending, region, "Misamis", "Malaybalay"))
	farmerB := e.approve(e.farmerB)
	pending := e.place(e.mk("fp@x.com", "Pia", models.RoleFarmer, models.StatusPending, region, province, "Malaybalay"), e.tenantA, nil)
	buyer := e.approve(e.place(e.mk("by@x.com", "Bea", models.RoleBuyer, models.StatusPending, region, province, "Malaybalay"), e.tenantA, nil))

	p := e.listProgram(e.staffA, "")
	if _, err := e.upload(e.staffA, p, "l.pdf", pdfBytes(500)); err != nil {
		t.Fatal(err)
	}

	allowed := map[string]*models.User{"farmerA": farmerA, "farmerA2": farmerA2, "staffA": e.staffA, "staffA2": e.staffA2, "super": e.super}
	for name, u := range allowed {
		if _, err := e.read(u, p); err != nil {
			t.Errorf("%s refused: %v", name, err)
		}
	}
	denied := map[string]*models.User{"farmer other town": farmerB, "farmer same name other province": farmerOtherProv, "pending farmer": pending, "buyer": buyer, "staff other town": e.staffB, "staff without region": e.noRegion}
	for name, u := range denied {
		if _, err := e.read(u, p); err == nil || !isRefusal(err) {
			t.Errorf("%s: err = %v, want 'unauthorized to ...'", name, err)
		}
	}
	// Out-of-town farmers get 403 even before a list exists (no hint whether one exists).
	empty := e.listProgram(e.staffA, "")
	if _, err := e.read(farmerB, empty); err == nil || errors.Is(err, ErrNoList) {
		t.Errorf("out-of-town farmer on empty program: %v", err)
	}

	// Managing: other town's staff, farmers and buyers are refused, audited as denied, and change nothing.
	for name, u := range map[string]*models.User{"staff other town": e.staffB, "farmer": farmerA, "buyer": buyer} {
		if _, err := e.upload(u, p, "x.pdf", pdfBytes(50)); err == nil || !isRefusal(err) {
			t.Errorf("%s upload: %v", name, err)
		}
		if err := e.prog.RemoveList(e.ctx, u.ID.Hex(), p.ID.Hex()); err == nil || !isRefusal(err) {
			t.Errorf("%s remove: %v", name, err)
		}
	}
	if after, _ := e.prog.GetProgramByID(e.ctx, p.ID.Hex()); after.ListFile == nil || after.ListFile.FileName != "l.pdf" || e.gridFiles() != 1 {
		t.Error("a refused request changed the list")
	}
	if n := e.count(models.AuditListReplace, models.AuditOutcomeDenied); n != 3 {
		t.Errorf("denied uploads logged = %d, want 3", n)
	}
	if n := e.count(models.AuditListRemove, models.AuditOutcomeDenied); n != 3 {
		t.Errorf("denied removals logged = %d, want 3", n)
	}
	if _, err := e.upload(e.super, p, "super.pdf", pdfBytes(50)); err != nil {
		t.Errorf("super admin upload: %v", err)
	}

	// Region-wide program (Super Admin, no municipality): farmers of the region view it, other region does not;
	// town staff may read it but not change it.
	wide := e.listProgram(e.super, region)
	if _, err := e.upload(e.super, wide, "wide.pdf", pdfBytes(50)); err != nil {
		t.Fatal(err)
	}
	for name, u := range map[string]*models.User{"farmerA": farmerA, "farmerB": farmerB, "staffA": e.staffA} {
		if _, err := e.read(u, wide); err != nil {
			t.Errorf("region-wide: %s refused: %v", name, err)
		}
	}
	elsewhere := e.approve(e.mk("fx@x.com", "Xan", models.RoleFarmer, models.StatusPending, "Region IV", "Cavite", "Imus"))
	if _, err := e.read(elsewhere, wide); err == nil {
		t.Error("farmer of another region read a region-wide list")
	}
	if _, err := e.upload(e.staffA, wide, "x.pdf", pdfBytes(50)); err == nil {
		t.Error("town staff changed a region-wide list")
	}
	// Nationwide (no region): every approved farmer may view.
	nation := e.listProgram(e.super, "")
	if _, err := e.upload(e.super, nation, "n.pdf", pdfBytes(50)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.read(elsewhere, nation); err != nil {
		t.Errorf("nationwide list refused: %v", err)
	}
}

func TestListNotifications(t *testing.T) {
	e := newAuditEnv(t)
	a1 := e.approve(e.farmerA)
	a2 := e.approve(e.place(e.mk("fa2@x.com", "Fran", models.RoleFarmer, models.StatusPending, region, province, "Malaybalay"), e.tenantA, nil))
	b := e.approve(e.farmerB)
	pending := e.place(e.mk("fp@x.com", "Pia", models.RoleFarmer, models.StatusPending, region, province, "Malaybalay"), e.tenantA, nil)
	otherProv := e.approve(e.mk("fop@x.com", "Olga", models.RoleFarmer, models.StatusPending, region, "Misamis", "Malaybalay"))

	p := e.listProgram(e.staffA, "")
	count := func(u *models.User) int {
		n, err := e.db.Collection("notifications").CountDocuments(e.ctx, bson.M{"user_id": u.ID})
		if err != nil {
			t.Fatal(err)
		}
		return int(n)
	}
	// A rejected upload notifies nobody.
	_, _ = e.upload(e.staffA, p, "bad.pdf", []byte("nope"))
	if count(a1)+count(a2)+count(b) != 0 {
		t.Fatal("failed upload sent notifications")
	}

	if _, err := e.upload(e.staffA, p, "l.pdf", pdfBytes(100)); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]int{"farmer1": count(a1), "farmer2": count(a2)} {
		if want != 1 {
			t.Errorf("%s notifications = %d, want 1", name, want)
		}
	}
	if count(b) != 0 || count(pending) != 0 || count(otherProv) != 0 || count(e.staffA) != 0 || count(e.super) != 0 {
		t.Errorf("notified the wrong people: other town %d, pending %d, same town name in another province %d, staff %d", count(b), count(pending), count(otherProv), count(e.staffA))
	}

	if _, err := e.upload(e.staffA, p, "l2.pdf", pdfBytes(100)); err != nil {
		t.Fatal(err)
	}
	if count(a1) != 2 {
		t.Errorf("after replace: %d notifications, want 2", count(a1))
	}
	var n models.Notification
	if err := e.db.Collection("notifications").FindOne(e.ctx, bson.M{"user_id": a1.ID, "title": bson.M{"$regex": "updated"}}).Decode(&n); err != nil || n.Link != "/programs" || !strings.Contains(n.Message, "Rice Subsidy") {
		t.Errorf("update notification: %+v err=%v", n, err)
	}
}

func TestListProgramRulesElsewhere(t *testing.T) {
	e := newAuditEnv(t)
	farmer := e.approve(e.farmerA)
	list := e.listProgram(e.staffA, "")
	if _, err := e.prog.SubmitApplication(e.ctx, farmer.ID.Hex(), list.ID.Hex(), models.SubmitApplicationRequest{FarmSizeHectares: 1}); err == nil {
		t.Error("application accepted on a list program")
	}
	app, _ := e.prog.CreateProgram(e.ctx, e.staffA.ID.Hex(), models.CreateProgramRequest{Title: "Training", Description: "d"})
	if _, err := e.prog.SubmitApplication(e.ctx, farmer.ID.Hex(), app.ID.Hex(), models.SubmitApplicationRequest{FarmSizeHectares: 1}); err != nil {
		t.Errorf("application program refused: %v", err)
	}
}

func TestListPublicJSONHidesInternals(t *testing.T) {
	e := newAuditEnv(t)
	p := e.listProgram(e.staffA, "")
	got, err := e.upload(e.staffA2, p, "l.pdf", pdfBytes(100)) // uploader differs from the creator (createdBy is public today)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(got)
	s := string(raw)
	if strings.Contains(s, got.ListFile.FileID.Hex()) || strings.Contains(s, e.staffA2.ID.Hex()) || strings.Contains(strings.ToLower(s), "fileid") || strings.Contains(strings.ToLower(s), "uploadedby") {
		t.Errorf("program JSON leaks internals: %s", s)
	}
	if !strings.Contains(s, `"fileName":"l.pdf"`) || !strings.Contains(s, `"type":"beneficiary_list"`) {
		t.Errorf("program JSON missing public fields: %s", s)
	}
}

// A platform program aimed at one city or municipality is read by the farmers of that place (by PSGC code), not by farmers of
// another place in the same region, and not by a tenant's staff (it is not region-wide).
func TestPlatformTownListIsForThatTownsFarmersOnly(t *testing.T) {
	e := newAuditEnv(t)
	town := e.tenantA.MunicipalityCode
	p, err := e.prog.CreateProgram(e.ctx, e.super.ID.Hex(), models.CreateProgramRequest{Title: "Town list", Description: "d", Type: "beneficiary_list", LocationCode: town})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.upload(e.super, p, "town.pdf", pdfBytes(50)); err != nil {
		t.Fatal(err)
	}
	local := e.approve(e.farmerA) // tenant A's town
	away := e.approve(e.farmerB)  // another town of the same region
	if _, err := e.read(local, p); err != nil {
		t.Errorf("farmer of the town refused: %v", err)
	}
	if _, err := e.read(away, p); err == nil {
		t.Error("farmer of another town read a town-level list")
	}
	if _, err := e.read(e.staffB, p); err == nil {
		t.Error("another town's staff read a town-level list")
	}
}

type listScanner struct {
	err   error
	calls int
}

func (l *listScanner) Scan(context.Context, []byte) error { l.calls++; return l.err }

// A beneficiary list the scanner refuses, or cannot check, is never stored; with a clean verdict it is kept as before.
func TestListUploadGoesThroughTheMalwareScanner(t *testing.T) {
	e := newAuditEnv(t)
	p := e.listProgram(e.staffA, "")

	for name, want := range map[string]error{"infected": scan.ErrInfected, "scanner down": scan.ErrUnavailable} {
		sc := &listScanner{err: want}
		e.prog.SetScanner(sc)
		if _, err := e.upload(e.staffA, p, "bad.pdf", pdfBytes(300)); !errors.Is(err, want) || sc.calls != 1 {
			t.Errorf("%s: err %v scans %d", name, err, sc.calls)
		}
		if e.gridFiles() != 0 {
			t.Errorf("%s: %d files stored", name, e.gridFiles())
		}
		if after, _ := e.prog.GetProgramByID(e.ctx, p.ID.Hex()); after.ListFile != nil {
			t.Errorf("%s: the program was changed", name)
		}
	}

	clean := &listScanner{}
	e.prog.SetScanner(clean)
	if got, err := e.upload(e.staffA, p, "ok.pdf", pdfBytes(300)); err != nil || got.ListFile == nil || clean.calls != 1 {
		t.Fatalf("clean list: %v scans %d", err, clean.calls)
	}
}
