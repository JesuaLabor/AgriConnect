package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/agriconnect/backend/internal/privatefile"
	"github.com/agriconnect/backend/internal/repository"
	"github.com/agriconnect/backend/internal/secret"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// The kinds of private picture, and the field each belongs to.
const (
	KindPaymentProof = "payment_proof" // a buyer's proof that a payment was made, seen by the two sides of the order
	KindPaymentQR    = "payment_qr"    // a seller's payment QR code, seen by the seller and by the other side of an order
	KindRSBSACard    = "rsbsa_card"    // a farmer's RSBSA card photo for a program application, seen by the farmer and that municipality's reviewers only (the Platform Admin never sees it: ListApplicationsByProgram swaps it for a note)
	KindFarmEvidence = "farm_evidence" // a farmer's photo or PDF about a farm, seen by the farmer and the municipality's farm verifiers
)

// ErrPrivateFile is returned for a private-picture address that is not one of the person's own uploads of the right kind.
var ErrPrivateFile = errors.New("that picture was not uploaded for this purpose")

// PrivateFileService stores payment proofs and QR codes sealed (AES-GCM, bound to the file) and opens them only through signed links.
type PrivateFileService struct {
	repo *repository.PrivateFileRepository
	ring *secret.Ring
}

// NewPrivateFileService creates the service; without a key ring nothing can be stored.
func NewPrivateFileService(repo *repository.PrivateFileRepository, ring *secret.Ring) *PrivateFileService {
	return &PrivateFileService{repo: repo, ring: ring}
}

func aadOf(id bson.ObjectID, owner bson.ObjectID, kind string) string {
	return "private-file:" + id.Hex() + ":" + owner.Hex() + ":" + kind
}

// Save seals and stores a cleaned picture for owner and returns its plain private address.
func (s *PrivateFileService) Save(ctx context.Context, owner bson.ObjectID, kind, contentType string, data []byte) (string, error) {
	if s.ring == nil {
		return "", errors.New("private pictures are not available (the encryption key is missing)")
	}
	if kind != KindPaymentProof && kind != KindPaymentQR && kind != KindFarmEvidence && kind != KindRSBSACard {
		return "", ErrPrivateFile
	}
	id := bson.NewObjectID()
	sealed, err := s.ring.Seal(data, aadOf(id, owner, kind))
	if err != nil {
		return "", err
	}
	if err := s.repo.Save(ctx, id, repository.PrivateFileMeta{Owner: owner, Kind: kind, ContentType: contentType, EncVersion: sealed.Version, EncNonce: sealed.Nonce}, strings.NewReader(string(sealed.Ciphertext))); err != nil {
		return "", err
	}
	return privatefile.Prefix + id.Hex(), nil
}

// Normalize is what a record may store for a picture field. Empty is fine. Anything else must be a private address of this kind that
// the person uploaded themselves, or the very same address the record already holds (so a screen can send back what it received).
// The signature part of an address is dropped. A public /uploads address is refused.
func (s *PrivateFileService) Normalize(ctx context.Context, actorID, kind, raw, existing string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	id, ok := privatefile.ID(raw)
	if !ok {
		return "", ErrBadUploadURL
	}
	plain := privatefile.Prefix + id
	if existing != "" && privatefile.Stored(existing) == plain {
		return plain, nil
	}
	oid, err := bson.ObjectIDFromHex(id)
	actor, aerr := bson.ObjectIDFromHex(actorID)
	if err != nil || aerr != nil {
		return "", ErrPrivateFile
	}
	m, err := s.repo.Meta(ctx, oid)
	if err != nil || m.Owner != actor || m.Kind != kind {
		return "", ErrPrivateFile
	}
	return plain, nil
}

// Open returns the picture's type and bytes. The caller has already checked a signed link.
func (s *PrivateFileService) Open(ctx context.Context, id string) (string, []byte, error) {
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil || s.ring == nil {
		return "", nil, repository.ErrPrivateFileNotFound
	}
	m, sealed, err := s.repo.Read(ctx, oid)
	if err != nil {
		return "", nil, err
	}
	plain, err := s.ring.Open(secret.Sealed{Ciphertext: sealed, Nonce: m.EncNonce, Version: m.EncVersion}, aadOf(oid, m.Owner, m.Kind))
	if err != nil {
		return "", nil, repository.ErrPrivateFileNotFound
	}
	return m.ContentType, plain, nil
}

// privatePicture checks a payment proof or QR address a client sent. With the private store wired in (always, in the running API) only
// private pictures of the right kind uploaded by the actor are accepted; without it (some tests) the older own-upload rule applies.
func privatePicture(ctx context.Context, p *PrivateFileService, legacy uploadURLs, actorID, kind, raw, existing string) (string, error) {
	if p == nil {
		return raw, legacy.check(raw)
	}
	return p.Normalize(ctx, actorID, kind, raw, existing)
}

// Type is the content type of a private file the actor uploaded for this kind (ErrPrivateFile for anything else).
func (s *PrivateFileService) Type(ctx context.Context, actorID, kind, address string) (string, error) {
	id, ok := privatefile.ID(address)
	if !ok {
		return "", ErrPrivateFile
	}
	oid, err := bson.ObjectIDFromHex(id)
	actor, aerr := bson.ObjectIDFromHex(actorID)
	if err != nil || aerr != nil {
		return "", ErrPrivateFile
	}
	m, err := s.repo.Meta(ctx, oid)
	if err != nil || m.Owner != actor || m.Kind != kind {
		return "", ErrPrivateFile
	}
	return m.ContentType, nil
}

// Delete removes a file its owner no longer needs (a detached evidence file). Someone else's file is left alone.
func (s *PrivateFileService) Delete(ctx context.Context, owner bson.ObjectID, address string) error {
	id, ok := privatefile.ID(address)
	if !ok {
		return nil
	}
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return nil
	}
	return s.repo.DeleteOwned(ctx, oid, owner)
}

// ErrCardTooOld is returned for an RSBSA card photo the clean-up job may soon delete.
var ErrCardTooOld = errors.New("This card photo is too old. Take or upload the photo again.")

// ErrStorage is a storage failure while checking a file (a 500, never blamed on the person's picture).
var ErrStorage = errors.New("storage unavailable")

// cardMaxAge is how old a card upload may be to be attached: a day less than orphanCardAge, so the clean-up job can never delete a card that was still attachable.
const cardMaxAge = orphanCardAge - 24*time.Hour

// Uploaded is when the private file was uploaded.
func (s *PrivateFileService) Uploaded(ctx context.Context, address string) (time.Time, error) {
	id, ok := privatefile.ID(address)
	oid, err := bson.ObjectIDFromHex(id)
	if !ok || err != nil {
		return time.Time{}, ErrPrivateFile
	}
	m, err := s.repo.Meta(ctx, oid)
	if errors.Is(err, repository.ErrPrivateFileNotFound) {
		return time.Time{}, ErrPrivateFile
	}
	if err != nil { // the server's fault, not the picture's: answered 500
		return time.Time{}, fmt.Errorf("%w: %v", ErrStorage, err)
	}
	return m.Uploaded, nil
}
