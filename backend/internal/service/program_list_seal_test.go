package service

import (
	"bytes"
	"encoding/base64"
	"io"
	"testing"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"github.com/agriconnect/backend/internal/secret"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// rawStored returns the bytes GridFS holds for a file: what a database leak or a backup would show.
func (e *auditEnv) rawStored(id bson.ObjectID) []byte {
	e.t.Helper()
	ds, err := e.db.GridFSBucket(options.GridFSBucket().SetName("program_lists")).OpenDownloadStream(e.ctx, id)
	if err != nil {
		e.t.Fatal(err)
	}
	defer ds.Close()
	b, _ := io.ReadAll(ds)
	return b
}

func ringOf(t *testing.T, key, old string) *secret.Ring {
	t.Helper()
	r, err := secret.NewRing(key, old)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func newKey(seed byte) string {
	return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{seed}, 32))
}

func TestBeneficiaryListsAreStoredEncrypted(t *testing.T) {
	e := newAuditEnv(t)
	farmer := e.approve(e.farmerA)
	p := e.listProgram(e.staffA, "")
	secretNames := append(pdfBytes(40), []byte(" Maria Santos, Juan dela Cruz")...)
	got, err := e.upload(e.staffA, p, "list.pdf", secretNames)
	if err != nil {
		t.Fatal(err)
	}
	stored := e.rawStored(got.ListFile.FileID)
	if bytes.Contains(stored, []byte("Maria Santos")) || bytes.HasPrefix(stored, []byte("%PDF")) {
		t.Fatal("the list is stored in the clear")
	}
	if got.ListFile.Size != int64(len(secretNames)) {
		t.Errorf("size %d, want the plain size %d (the ciphertext is longer)", got.ListFile.Size, len(secretNames))
	}
	if data, err := e.read(farmer, p); err != nil || !bytes.Equal(data, secretNames) {
		t.Fatalf("read back: %v", err)
	}
	// a copy of the stored bytes cannot be opened as another file or municipality's list
	_, enc, _ := e.progs().OpenListFile(e.ctx, p.TenantID, got.ListFile.FileID)
	ring := testRingFrom(e)
	if _, err := ring.Open(secret.Sealed{Ciphertext: stored, Nonce: enc.Nonce, Version: enc.Version}, listAAD(e.tenantB.ID, got.ListFile.FileID)); err == nil {
		t.Error("a list opened for another municipality")
	}
	if _, err := ring.Open(secret.Sealed{Ciphertext: stored, Nonce: enc.Nonce, Version: enc.Version}, listAAD(p.TenantID, bson.NewObjectID())); err == nil {
		t.Error("a list opened under another file id")
	}
}

func (e *auditEnv) progs() *repository.ProgramRepository {
	return repository.NewProgramRepository(e.db)
}

func testRingFrom(e *auditEnv) *secret.Ring { return e.prog.ring }

func TestOlderPlainListsAreServedThenSealed(t *testing.T) {
	e := newAuditEnv(t)
	farmer := e.approve(e.farmerA)
	p := e.listProgram(e.staffA, "")
	plain := append(pdfBytes(30), []byte(" Old List Names")...)
	// a list stored before encryption existed: plain bytes, no encryption metadata
	id := bson.NewObjectID()
	if err := e.progs().UploadListFile(e.ctx, p.TenantID, id, "old.pdf", bytes.NewReader(plain), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := e.progs().ReplaceList(e.ctx, repository.SystemScope("test"), p.ID, &models.ProgramList{FileID: id, FileName: "old.pdf", Size: int64(len(plain)), Version: 1, UploadedBy: e.staffA.ID}); err != nil {
		t.Fatal(err)
	}
	if data, err := e.read(farmer, p); err != nil || !bytes.Equal(data, plain) {
		t.Fatalf("an older plain list could not be read: %v", err)
	}
	n, err := e.prog.ResealLists(e.ctx)
	if err != nil || n != 1 {
		t.Fatalf("resealed %d (%v), want 1", n, err)
	}
	cur, _ := e.prog.GetProgramByID(e.ctx, p.ID.Hex())
	if cur.ListFile.FileID == id || bytes.Contains(e.rawStored(cur.ListFile.FileID), []byte("Old List Names")) {
		t.Error("the list was not replaced by a sealed copy")
	}
	if data, err := e.read(farmer, p); err != nil || !bytes.Equal(data, plain) {
		t.Fatalf("the sealed copy reads differently: %v", err)
	}
	if e.gridFiles() != 1 {
		t.Errorf("%d files remain, want only the sealed one", e.gridFiles())
	}
	if n, _ := e.prog.ResealLists(e.ctx); n != 0 {
		t.Error("a second run changed lists again")
	}
}

func TestListsFollowAKeyRotation(t *testing.T) {
	e := newAuditEnv(t)
	farmer := e.approve(e.farmerA)
	oldKey, newerKey := newKey(1), newKey(2)
	e.prog.SetRing(ringOf(t, oldKey, ""))
	p := e.listProgram(e.staffA, "")
	data := append(pdfBytes(20), []byte(" rotate me")...)
	if _, err := e.upload(e.staffA, p, "r.pdf", data); err != nil {
		t.Fatal(err)
	}
	// the master key rotates: the old key stays in the ring as the previous key
	e.prog.SetRing(ringOf(t, newerKey, oldKey))
	if got, err := e.read(farmer, p); err != nil || !bytes.Equal(got, data) {
		t.Fatalf("a list sealed with the previous key did not open: %v", err)
	}
	if n, err := e.prog.ResealLists(e.ctx); err != nil || n != 1 {
		t.Fatalf("resealed %d (%v)", n, err)
	}
	// the previous key is retired: the list still opens
	e.prog.SetRing(ringOf(t, newerKey, ""))
	if got, err := e.read(farmer, p); err != nil || !bytes.Equal(got, data) {
		t.Fatalf("after retiring the old key: %v", err)
	}
	// without any key nothing is stored in the clear
	e.prog.SetRing(nil)
	if _, err := e.upload(e.staffA, p, "n.pdf", data); err == nil {
		t.Error("a list was stored without a key")
	}
}
