package repository

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

var (
	ErrProgramNotFound     = errors.New("government program not found")
	ErrApplicationNotFound = errors.New("program application not found")
	ErrAlreadyApplied      = errors.New("you have already submitted an application for this program")
)

type ProgramRepository struct {
	progColl *mongo.Collection
	appColl  *mongo.Collection
	lists    *mongo.GridFSBucket // beneficiary-list PDFs
}

func NewProgramRepository(db *mongo.Database) *ProgramRepository {
	repo := &ProgramRepository{
		progColl: db.Collection("government_programs"),
		appColl:  db.Collection("program_applications"),
		lists:    db.GridFSBucket(options.GridFSBucket().SetName("program_lists")),
	}
	repo.ensureIndexes()
	return repo
}

func (r *ProgramRepository) ensureIndexes() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, _ = r.progColl.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "status", Value: 1}}},
		{Keys: bson.D{{Key: "deadline", Value: 1}}},
		{Keys: bson.D{{Key: "municipality", Value: 1}}},
	})

	_, _ = r.progColl.Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: "tenant_id", Value: 1}}})
	_, _ = r.appColl.Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: "tenant_id", Value: 1}}})
	_, _ = r.appColl.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "program_id", Value: 1}}},
		{Keys: bson.D{{Key: "farmer_id", Value: 1}}},
		{Keys: bson.D{{Key: "status", Value: 1}}},
		{Keys: bson.D{{Key: "submitted_docs", Value: 1}}}, // the orphan-card job looks a card up by its address
		ix("program_id", 1, "submitted_at", -1, "_id", -1),
	})
}

// CreateProgram creates a new program listing by LGU staff.
func (r *ProgramRepository) CreateProgram(ctx context.Context, prog *models.Program) error {
	prog.CreatedAt = time.Now()
	prog.UpdatedAt = time.Now()

	res, err := r.progColl.InsertOne(ctx, prog)
	if err != nil {
		return fmt.Errorf("insert program: %w", err)
	}

	if oid, ok := res.InsertedID.(bson.ObjectID); ok {
		prog.ID = oid
	}
	return nil
}

// ListPrograms retrieves all programs with optional status and municipality filter (a PSGC city or municipality code).
// If exactMunicipality is true, only programs strictly tagged with that municipality are returned.
// Otherwise, it includes programs for that municipality as well as nationwide/open programs (those without a code).
func (r *ProgramRepository) ListPrograms(ctx context.Context, status string, municipalityCode string, exactMunicipality bool) ([]models.Program, error) {
	query := bson.M{}
	switch status {
	case "":
		query["status"] = bson.M{"$ne": models.ProgramStatusDraft} // this list is public: a draft is never in it
	case string(models.ProgramStatusDraft):
		return []models.Program{}, nil // asking for drafts here gets none (the team's drafts come from ListDrafts)
	default:
		query["status"] = status
	}
	if municipalityCode != "" {
		if exactMunicipality {
			query["municipality_code"] = municipalityCode
		} else {
			query["$or"] = []bson.M{
				{"municipality_code": municipalityCode},
				{"municipality_code": ""},
				{"municipality_code": bson.M{"$exists": false}},
			}
		}
	}

	// unbounded: public programs of every municipality; AgriBot tools still filter by tenant after the read. Needs paging and a tenant filter (SCALING_STATUS.md)
	opts := options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}})
	cursor, err := r.progColl.Find(ctx, query, opts)
	if err != nil {
		return nil, fmt.Errorf("find programs: %w", err)
	}
	defer cursor.Close(ctx)

	var programs []models.Program
	if err := cursor.All(ctx, &programs); err != nil {
		return nil, fmt.Errorf("decode programs: %w", err)
	}
	if programs == nil {
		programs = []models.Program{}
	}
	return programs, nil
}

// ListDrafts returns the unpublished programs the scope may see (a tenant's own, or all for the Platform Admin), newest first.
func (r *ProgramRepository) ListDrafts(ctx context.Context, scope Scope) ([]models.Program, error) {
	// unbounded: one municipality's unpublished drafts (a handful)
	cursor, err := r.progColl.Find(ctx, scope.Filter(bson.M{"status": models.ProgramStatusDraft}), options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}}))
	if err != nil {
		return nil, fmt.Errorf("find drafts: %w", err)
	}
	defer cursor.Close(ctx)
	programs := []models.Program{}
	if err := cursor.All(ctx, &programs); err != nil {
		return nil, fmt.Errorf("decode drafts: %w", err)
	}
	return programs, nil
}

// PublishDraft makes a draft open. It is one conditional update: a program that is not (or no longer) a draft does not match, so a
// repeat or a race publishes once, and the scope keeps it to the person's own municipality.
func (r *ProgramRepository) PublishDraft(ctx context.Context, scope Scope, id bson.ObjectID) error {
	res, err := r.progColl.UpdateOne(ctx, scope.Filter(bson.M{"_id": id, "status": models.ProgramStatusDraft}),
		bson.M{"$set": bson.M{"status": models.ProgramStatusOpen, "updated_at": time.Now()}})
	if err != nil {
		return fmt.Errorf("publish draft: %w", err)
	}
	if res.MatchedCount == 0 {
		return ErrProgramNotFound
	}
	return nil
}

// DeleteDraft removes a draft (and only a draft: a published program is never deleted).
func (r *ProgramRepository) DeleteDraft(ctx context.Context, scope Scope, id bson.ObjectID) error {
	res, err := r.progColl.DeleteOne(ctx, scope.Filter(bson.M{"_id": id, "status": models.ProgramStatusDraft}))
	if err != nil {
		return fmt.Errorf("delete draft: %w", err)
	}
	if res.DeletedCount == 0 {
		return ErrProgramNotFound
	}
	return nil
}

// GetProgramByID fetches a single program by ID.
func (r *ProgramRepository) GetProgramByID(ctx context.Context, id bson.ObjectID) (*models.Program, error) {
	var prog models.Program
	err := r.progColl.FindOne(ctx, bson.M{"_id": id}).Decode(&prog)
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, ErrProgramNotFound
		}
		return nil, fmt.Errorf("find program by id: %w", err)
	}
	return &prog, nil
}

// UpdateProgramStatus changes open/closed status.
func (r *ProgramRepository) UpdateProgramStatus(ctx context.Context, scope Scope, id bson.ObjectID, status models.ProgramStatus) error {
	update := bson.M{
		"$set": bson.M{
			"status":     status,
			"updated_at": time.Now(),
		},
	}
	res, err := r.progColl.UpdateOne(ctx, scope.Filter(bson.M{"_id": id}), update)
	if err != nil {
		return fmt.Errorf("update program status: %w", err)
	}
	if res.MatchedCount == 0 {
		return ErrProgramNotFound
	}
	return nil
}

// CreateApplication submits a farmer's application for a program.
func (r *ProgramRepository) CreateApplication(ctx context.Context, app *models.ProgramApplication) error {
	// Check duplicate application
	var existing models.ProgramApplication
	err := r.appColl.FindOne(ctx, bson.M{"program_id": app.ProgramID, "farmer_id": app.FarmerID}).Decode(&existing)
	if err == nil {
		return ErrAlreadyApplied
	}

	app.CreatedAt = time.Now()
	app.UpdatedAt = time.Now()
	app.SubmittedAt = time.Now()
	app.Status = models.ApplicationStatusSubmitted

	res, err := r.appColl.InsertOne(ctx, app)
	if err != nil {
		return fmt.Errorf("insert application: %w", err)
	}

	if oid, ok := res.InsertedID.(bson.ObjectID); ok {
		app.ID = oid
	}
	return nil
}

// ListApplicationsByProgram lists one page of the applications of a program (LGU view), newest first; no limit = the newest MaxUnpaged.
func (r *ProgramRepository) ListApplicationsByProgram(ctx context.Context, scope Scope, programID bson.ObjectID, page Page) ([]models.ProgramApplication, error) {
	page = page.orDefault(MaxUnpaged)
	filter := scope.Filter(bson.M{"program_id": programID})
	if err := page.older(ctx, r.appColl, filter, "submitted_at", "tenant_id", "program_id"); err != nil {
		return nil, err
	}
	cursor, err := r.appColl.Find(ctx, filter, page.find("submitted_at"))
	if err != nil {
		return nil, fmt.Errorf("find applications by program: %w", err)
	}
	defer cursor.Close(ctx)

	var apps []models.ProgramApplication
	if err := cursor.All(ctx, &apps); err != nil {
		return nil, fmt.Errorf("decode applications: %w", err)
	}
	if apps == nil {
		apps = []models.ProgramApplication{}
	}
	return apps, nil
}

// ListApplicationsByFarmer lists all applications submitted by a farmer (Farmer view).
func (r *ProgramRepository) ListApplicationsByFarmer(ctx context.Context, farmerID bson.ObjectID) ([]models.ProgramApplication, error) {
	// unbounded: one farmer's own applications
	opts := options.Find().SetSort(bson.D{{Key: "submitted_at", Value: -1}})
	cursor, err := r.appColl.Find(ctx, bson.M{"farmer_id": farmerID}, opts)
	if err != nil {
		return nil, fmt.Errorf("find applications by farmer: %w", err)
	}
	defer cursor.Close(ctx)

	var apps []models.ProgramApplication
	if err := cursor.All(ctx, &apps); err != nil {
		return nil, fmt.Errorf("decode applications: %w", err)
	}
	if apps == nil {
		apps = []models.ProgramApplication{}
	}

	// Populate program titles
	for i := range apps {
		if prog, err := r.GetProgramByID(ctx, apps[i].ProgramID); err == nil {
			apps[i].ProgramTitle = prog.Title
		}
	}

	return apps, nil
}

// GetApplicationByID retrieves a single application by ID.
func (r *ProgramRepository) GetApplicationByID(ctx context.Context, scope Scope, appID bson.ObjectID) (*models.ProgramApplication, error) {
	var app models.ProgramApplication
	err := r.appColl.FindOne(ctx, scope.Filter(bson.M{"_id": appID})).Decode(&app)
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, ErrApplicationNotFound
		}
		return nil, fmt.Errorf("find application: %w", err)
	}
	return &app, nil
}

// UpdateApplicationStatus reviews and updates application status & remarks.
func (r *ProgramRepository) UpdateApplicationStatus(ctx context.Context, scope Scope, appID bson.ObjectID, status models.ApplicationStatus, remarks string, reviewerID bson.ObjectID) error {
	update := bson.M{
		"$set": bson.M{
			"status":      status,
			"remarks":     remarks,
			"reviewed_by": reviewerID,
			"updated_at":  time.Now(),
		},
	}
	res, err := r.appColl.UpdateOne(ctx, scope.Filter(bson.M{"_id": appID}), update)
	if err != nil {
		return fmt.Errorf("update application status: %w", err)
	}
	if res.MatchedCount == 0 {
		return ErrApplicationNotFound
	}
	return nil
}

// ListEnc says how a stored list file was encrypted (nil = an older file, stored as plain PDF bytes).
type ListEnc struct {
	Version uint32 // fingerprint of the key that sealed it (secret.Sealed.Version)
	Nonce   []byte
}

// UploadListFile stores src in GridFS under fileID. enc is recorded in the file's metadata when src holds ciphertext.
// A failed copy aborts the upload so no partial file is left behind.
// The file carries its municipality in its metadata, and OpenListFile checks it, so a file id can never be used to read another
// tenant's list (a platform-level program's list has no tenant).
func (r *ProgramRepository) UploadListFile(ctx context.Context, tenantID, fileID bson.ObjectID, filename string, src io.Reader, enc *ListEnc) error {
	meta := bson.D{{Key: "tenant_id", Value: tenantID}}
	if enc != nil {
		meta = append(meta, bson.E{Key: "enc_v", Value: int64(enc.Version)}, bson.E{Key: "enc_nonce", Value: enc.Nonce})
	}
	stream, err := r.lists.OpenUploadStreamWithID(ctx, fileID, filename, options.GridFSUpload().SetMetadata(meta))
	if err != nil {
		return fmt.Errorf("open list upload: %w", err)
	}
	if _, err := io.Copy(stream, src); err != nil {
		_ = stream.Abort()
		return fmt.Errorf("write list file: %w", err)
	}
	if err := stream.Close(); err != nil {
		return fmt.Errorf("close list upload: %w", err)
	}
	return nil
}

// OpenListFile opens a stored list for reading, only when the file belongs to tenantID (the zero id is the platform's own). The
// bytes are what was stored (ciphertext when enc is not nil). The caller must Close it.
func (r *ProgramRepository) OpenListFile(ctx context.Context, tenantID, fileID bson.ObjectID) (io.ReadCloser, *ListEnc, error) {
	ds, err := r.lists.OpenDownloadStream(ctx, fileID)
	if err != nil {
		return nil, nil, fmt.Errorf("open list file: %w", err)
	}
	var meta struct {
		TenantID bson.ObjectID `bson:"tenant_id"`
		EncV     int64         `bson:"enc_v"`
		EncNonce []byte        `bson:"enc_nonce"`
	}
	if f := ds.GetFile(); f == nil || bson.Unmarshal(f.Metadata, &meta) != nil || meta.TenantID != tenantID {
		_ = ds.Close()
		return nil, nil, ErrListFileForeign
	}
	var enc *ListEnc
	if len(meta.EncNonce) > 0 {
		if meta.EncV < 0 || meta.EncV > math.MaxUint32 {
			_ = ds.Close()
			return nil, nil, fmt.Errorf("open list file: the key version is damaged")
		}
		enc = &ListEnc{Version: uint32(meta.EncV), Nonce: meta.EncNonce}
	}
	return ds, enc, nil
}

// ProgramsWithLists returns the programs that have a list file attached (for re-sealing).
func (r *ProgramRepository) ProgramsWithLists(ctx context.Context) ([]models.Program, error) {
	// unbounded: programs that carry a beneficiary list (re-sealing job)
	cur, err := r.progColl.Find(ctx, bson.M{"list_file": bson.M{"$ne": nil}})
	if err != nil {
		return nil, fmt.Errorf("list programs with files: %w", err)
	}
	var out []models.Program
	if err := cur.All(ctx, &out); err != nil {
		return nil, fmt.Errorf("decode programs: %w", err)
	}
	return out, nil
}

// SwapListFile points a program at a re-sealed copy of its list, only if it still points at oldID (a replaced list is not undone).
func (r *ProgramRepository) SwapListFile(ctx context.Context, progID, oldID, newID bson.ObjectID) (bool, error) {
	res, err := r.progColl.UpdateOne(ctx, bson.M{"_id": progID, "list_file.file_id": oldID}, bson.M{"$set": bson.M{"list_file.file_id": newID}})
	if err != nil {
		return false, fmt.Errorf("swap list file: %w", err)
	}
	return res.ModifiedCount == 1, nil
}

// ErrListFileForeign is returned when a stored file does not belong to the municipality asking for it.
var ErrListFileForeign = errors.New("list file not found")

// DeleteListFile removes a stored list PDF; a file that is already gone is not an error.
func (r *ProgramRepository) DeleteListFile(ctx context.Context, fileID bson.ObjectID) error {
	if err := r.lists.Delete(ctx, fileID); err != nil && !errors.Is(err, mongo.ErrFileNotFound) {
		return fmt.Errorf("delete list file: %w", err)
	}
	return nil
}

// ReplaceList swaps the program's list metadata and returns the previous one (nil if none).
func (r *ProgramRepository) ReplaceList(ctx context.Context, scope Scope, id bson.ObjectID, list *models.ProgramList) (*models.ProgramList, error) {
	var before models.Program
	err := r.progColl.FindOneAndUpdate(ctx, scope.Filter(bson.M{"_id": id}),
		bson.M{"$set": bson.M{"list_file": list, "updated_at": time.Now()}},
		options.FindOneAndUpdate().SetReturnDocument(options.Before),
	).Decode(&before)
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, ErrProgramNotFound
		}
		return nil, fmt.Errorf("replace program list: %w", err)
	}
	return before.ListFile, nil
}

// ClearList removes the program's list metadata and returns the previous one (nil if none).
func (r *ProgramRepository) ClearList(ctx context.Context, scope Scope, id bson.ObjectID) (*models.ProgramList, error) {
	var before models.Program
	err := r.progColl.FindOneAndUpdate(ctx, scope.Filter(bson.M{"_id": id}),
		bson.M{"$unset": bson.M{"list_file": ""}, "$set": bson.M{"updated_at": time.Now()}},
		options.FindOneAndUpdate().SetReturnDocument(options.Before),
	).Decode(&before)
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, ErrProgramNotFound
		}
		return nil, fmt.Errorf("clear program list: %w", err)
	}
	return before.ListFile, nil
}

// BackfillProgramTenant files programs created by creatorID that have no tenant under tenantID (one-off migration).
func (r *ProgramRepository) BackfillProgramTenant(ctx context.Context, creatorID, tenantID bson.ObjectID) (int64, error) {
	res, err := r.progColl.UpdateMany(ctx,
		bson.M{"created_by": creatorID, "tenant_id": bson.M{"$exists": false}},
		bson.M{"$set": bson.M{"tenant_id": tenantID}})
	if err != nil {
		return 0, fmt.Errorf("backfill program tenant: %w", err)
	}
	return res.ModifiedCount, nil
}

// BackfillApplicationTenant files applications of the given farmers that have no tenant under tenantID.
func (r *ProgramRepository) BackfillApplicationTenant(ctx context.Context, farmerIDs []bson.ObjectID, tenantID bson.ObjectID) (int64, error) {
	if len(farmerIDs) == 0 {
		return 0, nil
	}
	res, err := r.appColl.UpdateMany(ctx,
		bson.M{"farmer_id": bson.M{"$in": farmerIDs}, "tenant_id": bson.M{"$exists": false}},
		bson.M{"$set": bson.M{"tenant_id": tenantID}})
	if err != nil {
		return 0, fmt.Errorf("backfill application tenant: %w", err)
	}
	return res.ModifiedCount, nil
}

// DocReferenced reports whether any application holds this document address in its submitted documents.
func (r *ProgramRepository) DocReferenced(ctx context.Context, address string) (bool, error) {
	n, err := r.appColl.CountDocuments(ctx, bson.M{"submitted_docs": address}, options.Count().SetLimit(1))
	if err != nil {
		return false, fmt.Errorf("count applications by document: %w", err)
	}
	return n > 0, nil
}
