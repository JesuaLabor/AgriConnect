package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/privatefile"
	"github.com/agriconnect/backend/internal/repository"
	"github.com/agriconnect/backend/internal/scan"
	"github.com/agriconnect/backend/internal/secret"
	"go.mongodb.org/mongo-driver/v2/bson"
)

type ProgramService struct {
	progRepo  *repository.ProgramRepository
	userRepo  *repository.UserRepository
	notifRepo *repository.NotificationRepository
	audit     *AuditService
	ring      *secret.Ring                 // seals beneficiary lists; nil = none can be stored
	farms     *repository.FarmRepository   // optional; applying with a farm and the reviewer's farm summary
	tenants   *repository.TenantRepository // optional; lets a suspended or cancelled municipality's governance close for its members
	uploadURLs
	private *PrivateFileService // RSBSA card pictures; nil only in tests that do not use them

	maxListBytes int64 // beneficiary-list PDF limit; 0 means the default (see SetListLimitMB)
	scanner      scan.Scanner
}

func NewProgramService(progRepo *repository.ProgramRepository, userRepo *repository.UserRepository, notifRepo *repository.NotificationRepository, audit *AuditService) *ProgramService {
	return &ProgramService{
		progRepo:  progRepo,
		userRepo:  userRepo,
		notifRepo: notifRepo,
		audit:     audit,
	}
}

// SetTenantRepo enables the municipality-status check on members' governance actions.
// SetFarms lets an application name one of the farmer's farms.
func (s *ProgramService) SetFarms(f *repository.FarmRepository) { s.farms = f }

func (s *ProgramService) SetPrivateFiles(p *PrivateFileService) { s.private = p }

func (s *ProgramService) SetTenantRepo(t *repository.TenantRepository) { s.tenants = t }

// ErrMunicipalityInactive is shown to a member whose municipality's subscription is suspended or cancelled: the marketplace
// stays open for them, program applications and beneficiary lists do not.
var ErrMunicipalityInactive = errors.New("your municipality's AgriConnect service is not active right now, so programs are unavailable. The marketplace is not affected")

// municipalityActive reports whether u's municipality may run governance (programs). A person without one, or a store
// that cannot be read, does not block here: the program's own tenant rules decide.
func (s *ProgramService) municipalityActive(ctx context.Context, u *models.User) bool {
	if s.tenants == nil || u.TenantID.IsZero() || models.IsStaffRole(u.Role) || u.Role == models.RoleSuperAdmin {
		return true
	}
	t, err := s.tenants.FindByID(ctx, u.TenantID)
	return err != nil || t.Usable(time.Now())
}

// CreateProgram creates a government program listing and publishes it (open).
func (s *ProgramService) CreateProgram(ctx context.Context, creatorID string, req models.CreateProgramRequest) (*models.Program, error) {
	return s.createProgram(ctx, creatorID, req, models.ProgramStatusOpen)
}

// CreateProgramDraft creates the same program as an unpublished draft: only the municipality's team sees it, nobody can apply, and it
// needs an explicit publish. It is what AgriBot saves after the person confirms.
func (s *ProgramService) CreateProgramDraft(ctx context.Context, creatorID string, req models.CreateProgramRequest) (*models.Program, error) {
	return s.createProgram(ctx, creatorID, req, models.ProgramStatusDraft)
}

func (s *ProgramService) createProgram(ctx context.Context, creatorID string, req models.CreateProgramRequest, status models.ProgramStatus) (*models.Program, error) {
	cOID, err := bson.ObjectIDFromHex(creatorID)
	if err != nil {
		return nil, fmt.Errorf("invalid creator ID: %w", err)
	}

	if err := s.check(req.ImageUrl); err != nil {
		return nil, err
	}
	if req.Title == "" {
		return nil, errors.New("program title is required")
	}
	if req.Description == "" {
		return nil, errors.New("program description is required")
	}

	// Fetch creator to determine role and jurisdiction
	creator, err := s.userRepo.FindByID(ctx, cOID)
	if err != nil {
		return nil, fmt.Errorf("fetch creator: %w", err)
	}

	progType := models.ProgramType(req.Type)
	switch progType {
	case "":
		progType = models.ProgramTypeApplication
	case models.ProgramTypeApplication, models.ProgramTypeBeneficiaryList:
	default:
		return nil, errors.New("invalid program type")
	}

	// A beneficiary-list program has no deadline (the web app ignores the zero value for this type).
	var deadline time.Time
	if progType != models.ProgramTypeBeneficiaryList {
		deadline, _ = time.Parse("2006-01-02", req.Deadline)
		if deadline.IsZero() {
			deadline = time.Now().AddDate(0, 1, 0) // Default 30 days
		}
	}

	// The place is never taken from free text: a tenant's team gets its own place, the Platform Admin chooses one by
	// PSGC code (locationCode) or publishes for everyone.
	var region, province, municipality string
	var codes models.PlaceCodes

	// A tenant's team needs the programs.manage permission and is strictly scoped to its own tenant (and the
	// place the tenant covers). Only the Platform Admin publishes platform-level programs (no tenant).
	var tenantID bson.ObjectID
	if models.IsStaffRole(creator.Role) {
		if err := authorize(creator, creator.TenantID, models.PermProgramsManage); err != nil {
			return nil, err
		}
		tenantID = creator.TenantID
		municipality = creator.Municipality
		province = creator.Province
		region = creator.Region
		codes = creator.PlaceCodes
		codes.BarangayCode = ""
	} else if creator.Role != models.RoleSuperAdmin {
		return nil, ErrForbidden
	} else if req.LocationCode != "" {
		loc, err := locate(req.LocationCode)
		if err != nil {
			return nil, err
		}
		region, province, municipality = loc.Region, loc.Province, loc.Municipality
		codes = codesOf(loc)
		codes.BarangayCode = ""
	}

	prog := &models.Program{
		Title:               req.Title,
		Description:         req.Description,
		Agency:              req.Agency,
		ImageUrl:            req.ImageUrl,
		Region:              region,
		Province:            province,
		Municipality:        municipality,
		PlaceCodes:          codes,
		EligibilityCriteria: req.EligibilityCriteria,
		RequiredDocuments:   req.RequiredDocuments,
		Deadline:            deadline,
		Status:              status,
		Type:                progType,
		RequireVerifiedFarm: req.RequireVerifiedFarm && progType == models.ProgramTypeApplication,
		TenantID:            tenantID,
		CreatedBy:           cOID,
	}
	if progType == models.ProgramTypeBeneficiaryList {
		// Empty (not null) so clients can always iterate these.
		prog.EligibilityCriteria = []string{}
		prog.RequiredDocuments = []string{}
	}

	if err := s.progRepo.CreateProgram(ctx, prog); err != nil {
		return nil, err
	}
	entry := models.AuditEntry{
		Action:       models.AuditProgramCreate,
		TargetType:   "program",
		TargetID:     prog.ID.Hex(),
		TargetLabel:  prog.Title,
		TenantID:     prog.TenantID,
		Region:       prog.Region,
		Province:     prog.Province,
		Municipality: prog.Municipality,
	}
	if status == models.ProgramStatusDraft {
		entry.Changes = map[string][2]string{"status": {"", string(models.ProgramStatusDraft)}}
		if via := auditVia(ctx); via != "" {
			entry.Note = "Draft saved through " + via + " (confirmed by the person)."
		}
	}
	s.audit.Log(ctx, creator, entry)
	return prog, nil
}

// ListPrograms fetches program listings with optional status, a city or municipality code, and an exact match flag.
func (s *ProgramService) ListPrograms(ctx context.Context, status, municipalityCode string, exactMunicipality bool) ([]models.Program, error) {
	return s.progRepo.ListPrograms(ctx, status, municipalityCodeOf(municipalityCode), exactMunicipality)
}

// GetProgramByID gets details of a program.
func (s *ProgramService) GetProgramByID(ctx context.Context, idStr string) (*models.Program, error) {
	id, err := bson.ObjectIDFromHex(idStr)
	if err != nil {
		return nil, fmt.Errorf("invalid program ID: %w", err)
	}
	prog, err := s.progRepo.GetProgramByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if prog.Status == models.ProgramStatusDraft {
		return nil, repository.ErrProgramNotFound // this fetch is public: a draft does not exist for it
	}
	return prog, nil
}

// ListDrafts returns the unpublished programs of the person's own municipality (the Platform Admin sees every draft).
func (s *ProgramService) ListDrafts(ctx context.Context, actorID string) ([]models.Program, error) {
	aOID, err := bson.ObjectIDFromHex(actorID)
	if err != nil {
		return nil, fmt.Errorf("invalid actor ID: %w", err)
	}
	actor, err := s.userRepo.FindByID(ctx, aOID)
	if err != nil {
		return nil, fmt.Errorf("fetch actor: %w", err)
	}
	if actor.Role != models.RoleSuperAdmin {
		if err := authorize(actor, actor.TenantID, models.PermProgramsManage); err != nil {
			return nil, err
		}
	}
	return s.progRepo.ListDrafts(ctx, repository.ScopeOf(actor))
}

// DeleteDraft removes an unpublished program. A published program is never deleted (close it instead).
func (s *ProgramService) DeleteDraft(ctx context.Context, actorID, idStr string) error {
	id, err := bson.ObjectIDFromHex(idStr)
	if err != nil {
		return fmt.Errorf("invalid program ID: %w", err)
	}
	aOID, err := bson.ObjectIDFromHex(actorID)
	if err != nil {
		return fmt.Errorf("invalid actor ID: %w", err)
	}
	actor, err := s.userRepo.FindByID(ctx, aOID)
	if err != nil {
		return fmt.Errorf("fetch actor: %w", err)
	}
	prog, err := s.progRepo.GetProgramByID(ctx, id)
	if err != nil {
		return err
	}
	entry := models.AuditEntry{
		Action: models.AuditProgramDraftDelete, TargetType: "program", TargetID: prog.ID.Hex(), TargetLabel: prog.Title,
		TenantID: prog.TenantID, Region: prog.Region, Province: prog.Province, Municipality: prog.Municipality,
	}
	if err := authorizeRecord(actor, prog.TenantID, models.PermProgramsManage); err != nil {
		entry.Outcome = models.AuditOutcomeDenied
		s.audit.Log(ctx, actor, entry)
		if errors.Is(err, ErrOtherTenant) {
			return err
		}
		return errors.New("unauthorized to delete this program")
	}
	if prog.Status != models.ProgramStatusDraft {
		return errors.New("only a draft can be deleted: close a published program instead")
	}
	if err := s.progRepo.DeleteDraft(ctx, repository.ScopeOf(actor), id); err != nil {
		return err
	}
	s.audit.Log(ctx, actor, entry)
	return nil
}

// UpdateProgramStatus changes open/closed status. LGU staff may only change programs in their own
// jurisdiction; Super Admin may change any.
func (s *ProgramService) UpdateProgramStatus(ctx context.Context, actorID, idStr string, status models.ProgramStatus) error {
	id, err := bson.ObjectIDFromHex(idStr)
	if err != nil {
		return fmt.Errorf("invalid program ID: %w", err)
	}
	aOID, err := bson.ObjectIDFromHex(actorID)
	if err != nil {
		return fmt.Errorf("invalid actor ID: %w", err)
	}
	if status != models.ProgramStatusOpen && status != models.ProgramStatusClosed {
		return errors.New("invalid program status")
	}

	actor, err := s.userRepo.FindByID(ctx, aOID)
	if err != nil {
		return fmt.Errorf("fetch actor: %w", err)
	}
	prog, err := s.progRepo.GetProgramByID(ctx, id)
	if err != nil {
		return err
	}

	entry := models.AuditEntry{
		Action:       models.AuditProgramStatus,
		TargetType:   "program",
		TargetID:     prog.ID.Hex(),
		TargetLabel:  prog.Title,
		TenantID:     prog.TenantID,
		Region:       prog.Region,
		Province:     prog.Province,
		Municipality: prog.Municipality,
		Changes:      map[string][2]string{"status": {string(prog.Status), string(status)}},
	}
	if err := authorizeRecord(actor, prog.TenantID, models.PermProgramsManage); err != nil {
		entry.Outcome = models.AuditOutcomeDenied
		s.audit.Log(ctx, actor, entry)
		if errors.Is(err, ErrOtherTenant) {
			return err
		}
		return errors.New("unauthorized to update this program")
	}

	if prog.Status == models.ProgramStatusDraft { // a draft has one move: publish (one conditional update, so a repeat or a race publishes once)
		if status != models.ProgramStatusOpen {
			return errors.New("a draft can only be published (set it to open) or deleted")
		}
		if err := s.progRepo.PublishDraft(ctx, repository.ScopeOf(actor), id); err != nil {
			return err
		}
		s.audit.Log(ctx, actor, entry)
		return nil
	}
	if err := s.progRepo.UpdateProgramStatus(ctx, repository.ScopeOf(actor), id, status); err != nil {
		return err
	}
	s.audit.Log(ctx, actor, entry)
	return nil
}

// SubmitApplication handles a farmer applying for a program.
func (s *ProgramService) SubmitApplication(ctx context.Context, farmerID string, programIDStr string, req models.SubmitApplicationRequest) (*models.ProgramApplication, error) {
	fOID, err := bson.ObjectIDFromHex(farmerID)
	if err != nil {
		return nil, fmt.Errorf("invalid farmer ID: %w", err)
	}
	pOID, err := bson.ObjectIDFromHex(programIDStr)
	if err != nil {
		return nil, fmt.Errorf("invalid program ID: %w", err)
	}

	// Fetch farmer info
	user, err := s.userRepo.FindByID(ctx, fOID)
	if err != nil {
		return nil, fmt.Errorf("fetch farmer details: %w", err)
	}

	if !s.municipalityActive(ctx, user) {
		return nil, ErrMunicipalityInactive
	}

	// Fetch program to check status
	prog, err := s.progRepo.GetProgramByID(ctx, pOID)
	if err != nil {
		return nil, err
	}
	if prog.Status == models.ProgramStatusDraft {
		return nil, repository.ErrProgramNotFound // an unpublished program does not exist for applicants
	}
	if prog.Type == models.ProgramTypeBeneficiaryList {
		return nil, errors.New("this program does not accept applications; see the beneficiary list")
	}
	if prog.Status != models.ProgramStatusOpen {
		return nil, errors.New("this government program is closed for applications")
	}

	// Verify municipal jurisdiction:
	// If program is scoped to a specific municipality, farmer must belong to that municipality
	progMun := strings.TrimSpace(prog.Municipality)
	if !prog.TenantID.IsZero() {
		// A tenant's program is only for farmers of that tenant.
		if user.TenantID != prog.TenantID {
			return nil, fmt.Errorf("this program is exclusively for farmers in %s (your registered municipality is %s)", progMun, strings.TrimSpace(user.Municipality))
		}
	} else if prog.MunicipalityCode != "" && user.MunicipalityCode != prog.MunicipalityCode {
		// A platform program aimed at one city or municipality is for the people of that place (by PSGC code, not by spelling).
		return nil, fmt.Errorf("this program is exclusively for farmers in %s (your registered municipality is %s)", progMun, strings.TrimSpace(user.Municipality))
	}

	farm, err := s.applicationFarm(ctx, prog, user, req.FarmID)
	if err != nil {
		return nil, err
	}
	docs, err := s.cleanDocs(ctx, farmerID, req.SubmittedDocs)
	if err != nil {
		return nil, err
	}
	size, crops := req.FarmSizeHectares, req.CropsGrown
	if farm != nil { // the farm's own numbers replace what was typed
		size, crops = farm.AreaHa, farm.Crops
		if crops == nil {
			crops = []string{}
		}
	}
	app := &models.ProgramApplication{
		ProgramID:              pOID,
		TenantID:               user.TenantID,
		FarmerID:               fOID,
		FarmerName:             user.FirstName + " " + user.LastName,
		FarmerPhone:            user.Phone,
		FarmerRegion:           user.Region,
		FarmerProvince:         user.Province,
		FarmerMunicipality:     user.Municipality,
		FarmerRegionCode:       user.RegionCode,
		FarmerMunicipalityCode: user.MunicipalityCode,
		FarmSizeHectares:       size,
		CropsGrown:             crops,
		RSBSANumber:            req.RSBSANumber,
		SubmittedDocs:          docs,
		Status:                 models.ApplicationStatusSubmitted,
	}

	if farm != nil {
		app.FarmID, app.FarmVerifiedAtApply = &farm.ID, farm.Status == models.FarmVerified
	}
	if err := s.progRepo.CreateApplication(ctx, app); err != nil {
		return nil, err
	}

	app.ProgramTitle = prog.Title
	return app, nil
}

// applicationOwner is the tenant that governs an application: the program's tenant, or for a platform-level
// program the applicant's own tenant (so a municipality reviews its own farmers' applications).
func applicationOwner(prog *models.Program, app *models.ProgramApplication) bson.ObjectID {
	if !prog.TenantID.IsZero() {
		return prog.TenantID
	}
	return app.TenantID
}

// ListApplicationsByProgram fetches the review queue the requester may see: a tenant's team sees applications
// of its own tenant's programs, or of its own farmers on platform-level programs.
func (s *ProgramService) ListApplicationsByProgram(ctx context.Context, actorID, programIDStr string) ([]models.ProgramApplication, error) {
	return s.ListApplicationsPage(ctx, actorID, programIDStr, repository.Page{})
}

// ListApplicationsPage is ListApplicationsByProgram one page at a time (newest first; before = the id of the last application seen).
func (s *ProgramService) ListApplicationsPage(ctx context.Context, actorID, programIDStr string, page repository.Page) ([]models.ProgramApplication, error) {
	actor, prog, err := s.loadActorAndProgram(ctx, actorID, programIDStr)
	if err != nil {
		return nil, err
	}
	if !prog.TenantID.IsZero() {
		if err := authorizeRecord(actor, prog.TenantID, models.PermApplicationsReview); err != nil {
			return nil, err
		}
	} else if !models.HasPermission(actor, models.PermApplicationsReview) || !canGovern(actor, actor.TenantID) {
		return nil, ErrForbidden
	}
	all, err := s.progRepo.ListApplicationsByProgram(ctx, repository.ScopeOf(actor), prog.ID, page)
	if err != nil {
		return nil, err
	}
	out := make([]models.ProgramApplication, 0, len(all))
	for i := range all {
		if authorize(actor, applicationOwner(prog, &all[i]), models.PermApplicationsReview) == nil {
			out = append(out, all[i])
		}
	}
	s.attachFarms(ctx, actor, out)
	hideCardsFromOutsiders(actor, out)
	return out, nil
}

// hideCardsFromOutsiders swaps private RSBSA card pictures for a plain note when the reader is not on the municipality's team
// (the Platform Admin never sees a card; same test as attachFarms). No private address is left, so no signed link is made.
func hideCardsFromOutsiders(actor *models.User, apps []models.ProgramApplication) {
	if !actor.TenantID.IsZero() && (actor.Role == models.RoleTenantAdmin || actor.Role == models.RoleLGUStaff) {
		return
	}
	for i := range apps {
		docs := make([]string, len(apps[i].SubmittedDocs))
		for j, d := range apps[i].SubmittedDocs {
			if strings.HasPrefix(d, "/api/files/") {
				d = "RSBSA card attached"
			}
			docs[j] = d
		}
		apps[i].SubmittedDocs = docs
	}
}

var (
	// ErrApplicationFarm: the farm an application names is not one the farmer may use (not theirs, another municipality's, or not sent yet).
	ErrApplicationFarm = errors.New("choose one of your own farms that you have sent to your municipality")
	// ErrFarmNotVerified: the program asks for a farm the municipality has verified.
	ErrFarmNotVerified = errors.New("this program needs a farm that your municipality has verified: mark your farm, send it for checking, and apply once it is verified")
)

// applicationFarm is the farm an application is made with: the farmer's own, of the program's municipality, and already sent (a draft is
// private, and a sent-back farm is not usable). With none named it is nil, unless the program asks for a verified farm.
func (s *ProgramService) applicationFarm(ctx context.Context, prog *models.Program, farmer *models.User, raw string) (*models.Farm, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		if prog.RequireVerifiedFarm {
			return nil, ErrFarmNotVerified
		}
		return nil, nil
	}
	fid, err := bson.ObjectIDFromHex(raw)
	if err != nil || s.farms == nil {
		return nil, ErrApplicationFarm
	}
	farm, err := s.farms.GetByFarmer(ctx, farmer.ID, fid)
	if err != nil || farm.TenantID != farmer.TenantID || (farm.Status != models.FarmSubmitted && farm.Status != models.FarmVerified) {
		return nil, ErrApplicationFarm // the same answer for a stranger's farm, a missing one and one that cannot be used
	}
	if prog.RequireVerifiedFarm && farm.Status != models.FarmVerified {
		return nil, ErrFarmNotVerified
	}
	return farm, nil
}

// attachFarms adds each application's linked farm as it is now. Only a municipality's own team gets it (the Platform Admin has no farm
// access), and only the summary: no outline, no centre.
func (s *ProgramService) attachFarms(ctx context.Context, actor *models.User, apps []models.ProgramApplication) {
	if s.farms == nil || actor.TenantID.IsZero() || (actor.Role != models.RoleTenantAdmin && actor.Role != models.RoleLGUStaff) {
		return
	}
	var ids []bson.ObjectID
	for i := range apps {
		if apps[i].FarmID != nil {
			ids = append(ids, *apps[i].FarmID)
		}
	}
	farms, err := s.farms.ListByIDsScoped(ctx, repository.TenantScope(actor.TenantID), ids)
	if err != nil {
		log.Printf("⚠️  could not read the farms linked to applications: %v", err)
		return
	}
	byID := make(map[bson.ObjectID]*models.Farm, len(farms))
	for i := range farms {
		byID[farms[i].ID] = &farms[i]
	}
	for i := range apps {
		if apps[i].FarmID == nil {
			continue
		}
		if f := byID[*apps[i].FarmID]; f != nil {
			apps[i].Farm = &models.ApplicationFarm{Name: f.Name, AreaHa: f.AreaHa, Barangay: f.Barangay, Crops: f.Crops, Verified: f.Status == models.FarmVerified}
		}
	}
}

// ListApplicationsByFarmer fetches list of submissions for farmer.
func (s *ProgramService) ListApplicationsByFarmer(ctx context.Context, farmerID string) ([]models.ProgramApplication, error) {
	fOID, err := bson.ObjectIDFromHex(farmerID)
	if err != nil {
		return nil, fmt.Errorf("invalid farmer ID: %w", err)
	}
	return s.progRepo.ListApplicationsByFarmer(ctx, fOID)
}

// ReviewApplication updates application status with optional remarks and notifies the farmer.
func (s *ProgramService) ReviewApplication(ctx context.Context, reviewerID string, appIDStr string, req models.UpdateApplicationStatusRequest) error {
	rOID, err := bson.ObjectIDFromHex(reviewerID)
	if err != nil {
		return fmt.Errorf("invalid reviewer ID: %w", err)
	}
	aOID, err := bson.ObjectIDFromHex(appIDStr)
	if err != nil {
		return fmt.Errorf("invalid application ID: %w", err)
	}

	switch req.Status {
	case models.ApplicationStatusSubmitted, models.ApplicationStatusUnderReview, models.ApplicationStatusApproved, models.ApplicationStatusRejected:
	default:
		return errors.New("invalid application status")
	}

	reviewer, err := s.userRepo.FindByID(ctx, rOID)
	if err != nil {
		return fmt.Errorf("fetch reviewer: %w", err)
	}
	// shortcut: read unscoped so a probe at another tenant's application is audited as denied below; every write is scoped.
	app, err := s.progRepo.GetApplicationByID(ctx, repository.PublicScope(), aOID)
	if err != nil {
		return err
	}
	prog, progErr := s.progRepo.GetProgramByID(ctx, app.ProgramID)
	if progErr != nil {
		return progErr
	}
	owner := applicationOwner(prog, app)
	if err := authorizeRecord(reviewer, owner, models.PermApplicationsReview); err != nil {
		s.audit.Log(ctx, reviewer, models.AuditEntry{
			Action:       models.AuditApplicationRev,
			TenantID:     owner,
			Outcome:      models.AuditOutcomeDenied,
			TargetType:   "application",
			TargetID:     app.ID.Hex(),
			TargetLabel:  fmt.Sprintf("%s — %s", app.FarmerName, prog.Title),
			Region:       app.FarmerRegion,
			Province:     app.FarmerProvince,
			Municipality: app.FarmerMunicipality,
		})
		return err
	}

	if err := s.progRepo.UpdateApplicationStatus(ctx, repository.ScopeOf(reviewer), aOID, req.Status, req.Remarks, rOID); err != nil {
		return err
	}

	progTitle := "Government Assistance Program"
	if prog.Title != "" {
		progTitle = prog.Title
	}

	// Audit: the event is filed under the applicant's jurisdiction. Programs created by Super Admin can be
	// region-wide (no municipality), which would make the entry invisible to every LGU staff member.
	auditEntry := models.AuditEntry{
		Action:       models.AuditApplicationRev,
		TargetType:   "application",
		TargetID:     app.ID.Hex(),
		TargetLabel:  fmt.Sprintf("%s — %s", app.FarmerName, progTitle),
		TenantID:     owner,
		Region:       app.FarmerRegion,
		Province:     app.FarmerProvince,
		Municipality: app.FarmerMunicipality,
		Changes:      map[string][2]string{"status": {string(app.Status), string(req.Status)}},
		Note:         req.Remarks,
	}
	s.audit.Log(ctx, reviewer, auditEntry)

	// Send in-app notification to the applicant farmer
	if s.notifRepo != nil {
		var notifTitle string
		var notifMsg string

		remarksDetail := ""
		if strings.TrimSpace(req.Remarks) != "" {
			remarksDetail = fmt.Sprintf(" Notes: %s", strings.TrimSpace(req.Remarks))
		}

		switch req.Status {
		case models.ApplicationStatusApproved:
			notifTitle = "🏛️ Program Application Approved!"
			notifMsg = fmt.Sprintf("Congratulations! Your application for \"%s\" has been APPROVED by the LGU.%s", progTitle, remarksDetail)
		case models.ApplicationStatusRejected:
			notifTitle = "🏛️ Program Application Update"
			notifMsg = fmt.Sprintf("Your application for \"%s\" was not approved by the LGU.%s", progTitle, remarksDetail)
		case models.ApplicationStatusUnderReview:
			notifTitle = "🏛️ Program Application Under Review"
			notifMsg = fmt.Sprintf("Your application for \"%s\" is currently being reviewed by the LGU.%s", progTitle, remarksDetail)
		default:
			notifTitle = "🏛️ Program Application Status Updated"
			notifMsg = fmt.Sprintf("Your application for \"%s\" status is now: %s.%s", progTitle, req.Status, remarksDetail)
		}

		_ = s.notifRepo.CreateNotification(ctx, &models.Notification{
			UserID:  app.FarmerID,
			Title:   notifTitle,
			Message: notifMsg,
			Type:    models.NotifTypeSystem,
			Link:    "/programs",
		})
	}

	return nil
}

const (
	maxSubmittedDocs   = 10
	maxSubmittedDocLen = 1000
)

// What cleanDocs refuses; the handler shows each message as a 400.
var (
	ErrTooManyDocs  = errors.New("an application can name at most 10 documents")
	ErrDocTooLong   = errors.New("a document note can have at most 1000 characters")
	ErrOneRSBSACard = errors.New("attach one RSBSA card photo")
)

// cleanDocs checks the documents an application names. They are titles and notes, except for one kind of picture: the RSBSA card, which
// must be the applicant's own private upload of that kind (stored as its plain private address). A public address, an outside URL or an
// embedded base64 picture is refused, so an ID document never sits in the application itself or at a public address.
func (s *ProgramService) cleanDocs(ctx context.Context, farmerID string, in []string) ([]string, error) {
	if len(in) > maxSubmittedDocs {
		return nil, ErrTooManyDocs
	}
	out := make([]string, 0, len(in))
	cards := 0
	for _, d := range in {
		d = strings.TrimSpace(d)
		if len(d) > maxSubmittedDocLen {
			return nil, ErrDocTooLong
		}
		if _, ok := privatefile.ID(d); ok {
			if s.private == nil {
				return nil, ErrPrivateFile
			}
			if cards++; cards > 1 {
				return nil, ErrOneRSBSACard
			}
			plain, err := s.private.Normalize(ctx, farmerID, KindRSBSACard, d, "")
			if err != nil {
				return nil, err
			}
			if at, err := s.private.Uploaded(ctx, plain); err != nil || time.Since(at) > cardMaxAge {
				if err != nil {
					return nil, err
				}
				return nil, ErrCardTooOld
			}
			d = plain
		} else if l := strings.ToLower(d); strings.HasPrefix(l, "/") || strings.HasPrefix(l, "http") || strings.HasPrefix(l, "data:") {
			return nil, ErrBadUploadURL
		}
		out = append(out, d)
	}
	return out, nil
}
