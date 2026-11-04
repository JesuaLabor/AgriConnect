package service

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/privatefile"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func privateEnv(t *testing.T) (*auditEnv, *PrivateFileService) {
	t.Helper()
	privatefile.SetKey("a-test-secret-a-test-secret-a-test-secret")
	e := newAuditEnv(t)
	svc := NewPrivateFileService(repository.NewPrivateFileRepository(e.db), testRing(t))
	e.usrs.SetPrivateFiles(svc)
	return e, svc
}

func TestPaymentPicturesAreSealedOwnedAndOfTheRightKind(t *testing.T) {
	e, svc := privateEnv(t)
	me, other := e.approve(e.farmerA), e.approve(e.farmerB)
	pic := append([]byte("\x89PNG\r\n\x1a\n"), []byte("recognisable-picture-bytes-account-number-0917")...)

	url, err := svc.Save(e.ctx, me.ID, KindPaymentQR, "image/png", pic)
	if err != nil || !strings.HasPrefix(url, privatefile.Prefix) {
		t.Fatalf("save: %q %v", url, err)
	}
	id, _ := privatefile.ID(url)
	oid, _ := bson.ObjectIDFromHex(id)
	// what the database holds is not the picture
	if _, raw, err := repository.NewPrivateFileRepository(e.db).Read(e.ctx, oid); err != nil || bytes.Contains(raw, []byte("account-number")) {
		t.Fatalf("the stored bytes are readable: %v", err)
	}
	// opening gives the picture back
	if ct, got, err := svc.Open(e.ctx, id); err != nil || ct != "image/png" || !bytes.Equal(got, pic) {
		t.Fatalf("open: %q %v", ct, err)
	}
	signed := privatefile.Sign(url)
	check := func(who *models.User, kind, raw, existing string) error {
		_, err := svc.Normalize(e.ctx, who.ID.Hex(), kind, raw, existing)
		return err
	}
	if got, err := svc.Normalize(e.ctx, me.ID.Hex(), KindPaymentQR, signed, ""); err != nil || got != url {
		t.Errorf("the owner, with a signed link: %q %v (the signature must be dropped)", got, err)
	}
	if err := check(other, KindPaymentQR, signed, ""); !errors.Is(err, ErrPrivateFile) {
		t.Errorf("another person used my picture: %v", err)
	}
	if err := check(me, KindPaymentProof, url, ""); !errors.Is(err, ErrPrivateFile) {
		t.Errorf("a QR code was accepted as a payment proof: %v", err)
	}
	if err := check(me, KindPaymentQR, "/uploads/public.png", ""); !errors.Is(err, ErrBadUploadURL) {
		t.Errorf("a public address was accepted: %v", err)
	}
	if err := check(me, KindPaymentQR, privatefile.Prefix+strings.Repeat("0", 24), ""); !errors.Is(err, ErrPrivateFile) {
		t.Errorf("an id nobody uploaded was accepted: %v", err)
	}
	if got, err := svc.Normalize(e.ctx, me.ID.Hex(), KindPaymentQR, "", url); err != nil || got != "" {
		t.Errorf("clearing a picture: %q %v", got, err)
	}
	// the same address a record already holds may be sent back by someone else (the other side saving the record)
	if got, err := svc.Normalize(e.ctx, other.ID.Hex(), KindPaymentProof, signed, url); err != nil || got != url {
		t.Errorf("sending back what the record holds: %q %v", got, err)
	}
	// the sealed bytes are bound to the owner and the kind: a copy moved to another record does not open
	if _, err := e.db.Collection("private_files.files").UpdateOne(e.ctx, bson.M{"_id": oid}, bson.M{"$set": bson.M{"metadata.kind": KindPaymentProof}}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.Open(e.ctx, id); err == nil {
		t.Error("a file whose kind was changed still opened")
	}
}

func TestProfileQRCodesMustBePrivatePicturesAndLeaveSigned(t *testing.T) {
	e, svc := privateEnv(t)
	me := e.approve(e.farmerA)
	qr, _ := svc.Save(e.ctx, me.ID, KindPaymentQR, "image/png", []byte("\x89PNG\r\n\x1a\nqr"))
	pub := "/uploads/qr.png"
	if _, err := e.usrs.UpdateProfile(e.ctx, me.ID.Hex(), models.UpdateProfileRequest{GCashQrURL: &pub}); !errors.Is(err, ErrBadUploadURL) {
		t.Errorf("a public QR address was accepted: %v", err)
	}
	signed := privatefile.Sign(qr)
	got, err := e.usrs.UpdateProfile(e.ctx, me.ID.Hex(), models.UpdateProfileRequest{GCashQrURL: &signed})
	if err != nil {
		t.Fatal(err)
	}
	stored, _ := e.users.FindByID(e.ctx, me.ID)
	if stored.GCashQrURL != qr {
		t.Errorf("the record stores %q, want the plain address %q", stored.GCashQrURL, qr)
	}
	b, _ := json.Marshal(got)
	if !strings.Contains(string(b), qr+"?exp=") || !strings.Contains(string(b), "sig=") {
		t.Errorf("the answer to the owner has no signed link: %s", b)
	}
	// saving what the screen received again (with the old signature) is fine and does not change the stored value
	if _, err := e.usrs.UpdateProfile(e.ctx, me.ID.Hex(), models.UpdateProfileRequest{GCashQrURL: &signed}); err != nil {
		t.Errorf("saving the same picture again: %v", err)
	}
	// and the signature never reaches the database
	raw := e.one("users", bson.M{"_id": me.ID})
	if v, _ := raw["gcash_qr_url"].(string); strings.Contains(v, "sig=") {
		t.Errorf("a signature was stored: %q", v)
	}
}

func TestOrdersShowProofsOnlyAsSignedLinks(t *testing.T) {
	privatefile.SetKey("a-test-secret-a-test-secret-a-test-secret")
	plain := privatefile.Prefix + strings.Repeat("ab", 12)
	for name, v := range map[string]interface{}{
		"crop order":   models.ProduceTransaction{PaymentProofURL: plain},
		"supply order": &models.SupplyOrder{PaymentProofURL: plain},
		"public view":  models.PublicUserProfile{GCashQrURL: plain, MayaQrURL: plain, BankQrURL: "/uploads/old.png"},
	} {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), plain+"?exp=") {
			t.Errorf("%s is not signed: %s", name, b)
		}
	}
	b, _ := json.Marshal(models.PublicUserProfile{BankQrURL: "/uploads/old.png"})
	if !strings.Contains(string(b), `"/uploads/old.png"`) {
		t.Errorf("a public address was changed: %s", b)
	}
}
