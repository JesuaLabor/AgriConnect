package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/privatefile"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestOrphanCardJobDeletesOnlyOldUnreferencedCards(t *testing.T) {
	f := newFarmEnv(t)
	e := f.auditEnv
	privatefile.SetKey("a-test-secret-a-test-secret-a-test-secret")
	files := repository.NewPrivateFileRepository(e.db)
	priv := NewPrivateFileService(files, testRing(t))
	f.prog.SetPrivateFiles(priv)
	job := OrphanCardJob(files, repository.NewProgramRepository(e.db))
	now := time.Now()
	png := append([]byte("\x89PNG\r\n\x1a\n"), []byte("x")...)
	age := func(addr string, ageDays int) {
		id := mustID(t, addr)
		if _, err := e.db.Collection("private_files.files").UpdateOne(e.ctx, bson.M{"_id": id}, bson.M{"$set": bson.M{"uploadDate": now.AddDate(0, 0, -ageDays)}}); err != nil {
			t.Fatal(err)
		}
	}
	save := func(kind string, ageDays int) string {
		addr, err := priv.Save(e.ctx, f.farmer.ID, kind, "image/png", png)
		if err != nil {
			t.Fatal(err)
		}
		age(addr, ageDays)
		return addr
	}
	exists := func(addr string) bool { _, err := files.Meta(e.ctx, mustID(t, addr)); return err == nil }

	orphan, referenced, young := save(KindRSBSACard, 0), save(KindRSBSACard, 0), save(KindRSBSACard, 2)
	proof, qr, evidence := save(KindPaymentProof, 30), save(KindPaymentQR, 30), save(KindFarmEvidence, 30)
	// attach through the real application path, then let the upload grow old
	if _, err := f.prog.SubmitApplication(e.ctx, f.farmer.ID.Hex(), f.program(false).ID.Hex(), models.SubmitApplicationRequest{FarmSizeHectares: 1, CropsGrown: []string{"rice"}, SubmittedDocs: []string{"RSBSA Card", referenced}}); err != nil {
		t.Fatal(err)
	}
	age(orphan, 10)
	age(referenced, 10)

	got, err := job.Run(e.ctx, now)
	if err != nil || got["deleted"] != 1 {
		t.Fatalf("run: %v %v", got, err)
	}
	for name, c := range map[string]struct {
		addr string
		want bool
	}{"orphan": {orphan, false}, "referenced": {referenced, true}, "young": {young, true}, "proof": {proof, true}, "qr": {qr, true}, "evidence": {evidence, true}} {
		if exists(c.addr) != c.want {
			t.Errorf("%s: exists = %v, want %v", name, !c.want, c.want)
		}
	}
	if again, err := job.Run(e.ctx, now); err != nil || again["deleted"] != 0 {
		t.Errorf("a second run deleted again: %v %v", again, err)
	}
}

func mustID(t *testing.T, addr string) bson.ObjectID {
	t.Helper()
	id, err := bson.ObjectIDFromHex(strings.TrimPrefix(addr, privatefile.Prefix))
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestApproverReminderJob(t *testing.T) {
	f := newFarmEnv(t)
	e := f.auditEnv
	notifs := repository.NewNotificationRepository(e.db)
	job := ApproverReminderJob(e.tenants, e.users, f.repo, notifs, nil)
	now := time.Now()
	old := now.AddDate(0, 0, -4)

	adminA := e.adminOf(e.tenantA, "ta@x.com")
	approver := e.staffWith(e.tenantA, "ap@x.com", models.PermUsersApprove)
	verifier := e.staffWith(e.tenantA, "vf@x.com", models.PermFarmsVerify)
	other := e.staffWith(e.tenantA, "ot@x.com", models.PermPricesRecord)
	adminB := e.adminOf(e.tenantB, "tb@x.com")

	// tenant A: two old pending registrations + one fresh one; tenant B one
	for _, em := range []string{"p1@x.com", "p2@x.com"} {
		e.setUser(e.pendingFarmer(em), bson.M{"created_at": old})
	}
	e.pendingFarmer("fresh@x.com")
	e.setUser(e.farmerB, bson.M{"created_at": old, "status": models.StatusPending}) // tenant B has its own single waiting registration

	// farms: one sent 4 days ago, one sent just now
	oldFarm := f.submit(f.farmer, f.create(f.farmer, "Secret North Field", ringAt(0, 0, 100)))
	f.submit(f.other, f.create(f.other, "Fresh Field", ringAt(500, 0, 100)))
	if _, err := e.db.Collection("farms").UpdateOne(e.ctx, bson.M{"_id": oldFarm.ID}, bson.M{"$set": bson.M{"submitted_at": now.AddDate(0, 0, -6)}}); err != nil {
		t.Fatal(err)
	}

	got, err := job.Run(e.ctx, now)
	if err != nil || got["registrations"] != 2 || got["farms"] != 1 {
		t.Fatalf("first run: %v %v", got, err)
	}
	msgs := func(u *models.User) []models.Notification {
		cur, err := e.db.Collection("notifications").Find(e.ctx, bson.M{"user_id": u.ID})
		if err != nil {
			t.Fatal(err)
		}
		var ns []models.Notification
		if err := cur.All(e.ctx, &ns); err != nil {
			t.Fatal(err)
		}
		return ns
	}
	if n := msgs(approver); len(n) != 1 || !strings.Contains(n[0].Message, ": 2.") || n[0].Link != "/lgu/approvals" || n[0].Type != models.NotifTypeSystem {
		t.Errorf("approver: %+v", n)
	}
	if n := msgs(verifier); len(n) != 1 || !strings.Contains(n[0].Message, ": 1.") || n[0].Link != "/lgu/farms" {
		t.Errorf("verifier: %+v", n)
	}
	if n := msgs(adminA); len(n) != 2 {
		t.Errorf("tenant admin should get both: %+v", n)
	}
	if len(msgs(other)) != 0 {
		t.Error("staff without the permission were notified")
	}
	if n := msgs(adminB); len(n) != 1 || !strings.Contains(n[0].Message, ": 1.") {
		t.Errorf("tenant B must see only its own count: %+v", n)
	}
	// counts only: nothing personal in any text
	for _, u := range []*models.User{approver, verifier, adminA} {
		for _, n := range msgs(u) {
			txt := n.Title + n.Message
			for _, bad := range []string{"@", "Secret", "North", "Field", "p1", "Pen", "Fay", "Flo"} {
				if strings.Contains(txt, bad) {
					t.Errorf("%q leaked into %q", bad, txt)
				}
			}
		}
	}

	// the same window: a repeated run (even later the same day) sends nothing
	if again, err := job.Run(e.ctx, now.Add(time.Hour)); err != nil || again["registrations"] != 0 || again["farms"] != 0 {
		t.Errorf("repeat: %v %v", again, err)
	}
	// 3 days later it reminds again
	if later, err := job.Run(e.ctx, now.Add(approverGap+time.Minute)); err != nil || later["registrations"] != 2 || later["farms"] != 1 {
		t.Errorf("after the gap: %v %v", later, err)
	}
}

func TestApproverReminderJobSkipsAnInactiveTenant(t *testing.T) {
	f := newFarmEnv(t)
	e := f.auditEnv
	job := ApproverReminderJob(e.tenants, e.users, f.repo, repository.NewNotificationRepository(e.db), nil)
	approver := e.staffWith(e.tenantA, "ap@x.com", models.PermUsersApprove)
	e.setUser(e.pendingFarmer("pp@x.com"), bson.M{"created_at": time.Now().AddDate(0, 0, -5)})
	for _, st := range []string{models.TenantSuspended, models.TenantCancelled} {
		e.setTenant(e.tenantA, bson.M{"status": st})
		if got, err := job.Run(e.ctx, time.Now()); err != nil || got["registrations"] != 0 || e.notifications(approver) != 0 {
			t.Fatalf("%s tenant was reminded: %v %v", st, got, err)
		}
	}
}

func TestACardTooOldToSurviveTheCleanUpCannotBeAttached(t *testing.T) {
	f := newFarmEnv(t)
	privatefile.SetKey("a-test-secret-a-test-secret-a-test-secret")
	priv := NewPrivateFileService(repository.NewPrivateFileRepository(f.db), testRing(t))
	f.prog.SetPrivateFiles(priv)
	p := f.program(false)
	png := append([]byte("\x89PNG\r\n\x1a\n"), []byte("x")...)
	card := func(age time.Duration) string {
		addr, err := priv.Save(f.ctx, f.farmer.ID, KindRSBSACard, "image/png", png)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.db.Collection("private_files.files").UpdateOne(f.ctx, bson.M{"_id": mustID(t, addr)}, bson.M{"$set": bson.M{"uploadDate": time.Now().Add(-age)}}); err != nil {
			t.Fatal(err)
		}
		return addr
	}
	apply := func(addr string) error {
		_, err := f.prog.SubmitApplication(f.ctx, f.farmer.ID.Hex(), p.ID.Hex(), models.SubmitApplicationRequest{FarmSizeHectares: 1, CropsGrown: []string{"rice"}, SubmittedDocs: []string{addr}})
		return err
	}
	if err := apply(card(6*24*time.Hour + 12*time.Hour)); !errors.Is(err, ErrCardTooOld) {
		t.Errorf("a 6.5-day-old card: %v", err)
	}
	if err := apply(card(time.Minute)); err != nil {
		t.Errorf("a fresh card: %v", err)
	}
}

// A storage failure while reading a card's age is the server's fault (500), never blamed on the picture; a missing file stays a picture problem.
func TestCardAgeLookupFailureIsAStorageError(t *testing.T) {
	f := newFarmEnv(t)
	privatefile.SetKey("a-test-secret-a-test-secret-a-test-secret")
	priv := NewPrivateFileService(repository.NewPrivateFileRepository(f.db), testRing(t))
	png := append([]byte("\x89PNG\r\n\x1a\n"), []byte("x")...)
	addr, err := priv.Save(f.ctx, f.farmer.ID, KindRSBSACard, "image/png", png)
	if err != nil {
		t.Fatal(err)
	}
	gone, cancel := context.WithCancel(f.ctx)
	cancel()
	if _, err := priv.Uploaded(gone, addr); !errors.Is(err, ErrStorage) || errors.Is(err, ErrPrivateFile) {
		t.Errorf("storage failure: %v", err)
	}
	if _, err := priv.Uploaded(f.ctx, "/api/files/"+bson.NewObjectID().Hex()); !errors.Is(err, ErrPrivateFile) {
		t.Errorf("missing file: %v", err)
	}
}
