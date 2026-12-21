package repository

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// ErrPrivateFileNotFound is returned when a private picture does not exist.
var ErrPrivateFileNotFound = errors.New("private file not found")

// PrivateFileMeta is what is stored next to a private picture.
type PrivateFileMeta struct {
	Owner       bson.ObjectID
	Kind        string
	ContentType string
	EncVersion  uint32
	EncNonce    []byte
	Uploaded    time.Time // set when read back (GridFS upload date)
}

// PrivateFileRepository keeps payment proofs and payment QR codes in GridFS (bucket private_files), sealed by the service.
type PrivateFileRepository struct{ bucket *mongo.GridFSBucket }

// NewPrivateFileRepository creates the repository.
func NewPrivateFileRepository(db *mongo.Database) *PrivateFileRepository {
	return &PrivateFileRepository{bucket: db.GridFSBucket(options.GridFSBucket().SetName("private_files"))}
}

// Save stores sealed bytes under id.
func (r *PrivateFileRepository) Save(ctx context.Context, id bson.ObjectID, m PrivateFileMeta, sealed io.Reader) error {
	meta := bson.D{{Key: "owner", Value: m.Owner}, {Key: "kind", Value: m.Kind}, {Key: "ct", Value: m.ContentType},
		{Key: "enc_v", Value: int64(m.EncVersion)}, {Key: "enc_nonce", Value: m.EncNonce}}
	st, err := r.bucket.OpenUploadStreamWithID(ctx, id, id.Hex(), options.GridFSUpload().SetMetadata(meta))
	if err != nil {
		return fmt.Errorf("open private upload: %w", err)
	}
	if _, err := io.Copy(st, sealed); err != nil {
		_ = st.Abort()
		return fmt.Errorf("write private file: %w", err)
	}
	if err := st.Close(); err != nil {
		return fmt.Errorf("close private upload: %w", err)
	}
	return nil
}

// Meta reads a file's metadata without its bytes.
func (r *PrivateFileRepository) Meta(ctx context.Context, id bson.ObjectID) (*PrivateFileMeta, error) {
	ds, err := r.bucket.OpenDownloadStream(ctx, id)
	if err != nil {
		if errors.Is(err, mongo.ErrFileNotFound) {
			return nil, ErrPrivateFileNotFound
		}
		return nil, fmt.Errorf("open private file: %w", err)
	}
	defer ds.Close()
	return metaOf(ds)
}

func metaOf(ds *mongo.GridFSDownloadStream) (*PrivateFileMeta, error) {
	f := ds.GetFile()
	if f == nil {
		return nil, ErrPrivateFileNotFound
	}
	var raw struct {
		Owner bson.ObjectID `bson:"owner"`
		Kind  string        `bson:"kind"`
		CT    string        `bson:"ct"`
		EncV  int64         `bson:"enc_v"`
		Nonce []byte        `bson:"enc_nonce"`
	}
	if err := bson.Unmarshal(f.Metadata, &raw); err != nil || raw.EncV < 0 || raw.EncV > 1<<32-1 {
		return nil, ErrPrivateFileNotFound
	}
	return &PrivateFileMeta{Owner: raw.Owner, Kind: raw.Kind, ContentType: raw.CT, EncVersion: uint32(raw.EncV), EncNonce: raw.Nonce, Uploaded: f.UploadDate}, nil
}

// Read returns the metadata and the stored (sealed) bytes.
func (r *PrivateFileRepository) Read(ctx context.Context, id bson.ObjectID) (*PrivateFileMeta, []byte, error) {
	ds, err := r.bucket.OpenDownloadStream(ctx, id)
	if err != nil {
		if errors.Is(err, mongo.ErrFileNotFound) {
			return nil, nil, ErrPrivateFileNotFound
		}
		return nil, nil, fmt.Errorf("open private file: %w", err)
	}
	defer ds.Close()
	m, err := metaOf(ds)
	if err != nil {
		return nil, nil, err
	}
	b, err := io.ReadAll(io.LimitReader(ds, 16<<20))
	if err != nil {
		return nil, nil, fmt.Errorf("read private file: %w", err)
	}
	return m, b, nil
}

// DeleteOwned removes a file only when it belongs to owner; a missing or foreign file is not an error and nothing is removed.
func (r *PrivateFileRepository) DeleteOwned(ctx context.Context, id, owner bson.ObjectID) error {
	m, err := r.Meta(ctx, id)
	if errors.Is(err, ErrPrivateFileNotFound) || (err == nil && m.Owner != owner) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := r.bucket.Delete(ctx, id); err != nil && !errors.Is(err, mongo.ErrFileNotFound) {
		return fmt.Errorf("delete private file: %w", err)
	}
	return nil
}

// OlderThanID lists up to limit files of one kind uploaded before cutoff, oldest id first, starting after the id `after` (zero = from
// the start). The job pages through with the last id it saw, so files that are kept never block the ones behind them.
func (r *PrivateFileRepository) OlderThanID(ctx context.Context, kind string, cutoff time.Time, after bson.ObjectID, limit int64) ([]bson.ObjectID, error) {
	q := bson.M{"metadata.kind": kind, "uploadDate": bson.M{"$lt": cutoff}}
	if !after.IsZero() {
		q["_id"] = bson.M{"$gt": after}
	}
	cur, err := r.bucket.GetFilesCollection().Find(ctx, q, options.Find().SetSort(bson.D{{Key: "_id", Value: 1}}).SetLimit(limit).SetProjection(bson.M{"_id": 1}))
	if err != nil {
		return nil, fmt.Errorf("list old private files: %w", err)
	}
	defer cur.Close(ctx)
	var docs []struct {
		ID bson.ObjectID `bson:"_id"`
	}
	if err := cur.All(ctx, &docs); err != nil {
		return nil, fmt.Errorf("decode private files: %w", err)
	}
	ids := make([]bson.ObjectID, len(docs))
	for i, d := range docs {
		ids[i] = d.ID
	}
	return ids, nil
}

// Remove deletes a file by id whoever owns it (only the clean-up job calls it, for files no record points at). A missing file is not an error.
func (r *PrivateFileRepository) Remove(ctx context.Context, id bson.ObjectID) error {
	if err := r.bucket.Delete(ctx, id); err != nil && !errors.Is(err, mongo.ErrFileNotFound) {
		return fmt.Errorf("delete private file: %w", err)
	}
	return nil
}
