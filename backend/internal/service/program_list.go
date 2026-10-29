package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"go.mongodb.org/mongo-driver/v2/bson"
)

const defaultListMaxBytes = 10 << 20

var (
	// ErrNoList: the program has no beneficiary list attached (maps to 404).
	ErrNoList = errors.New("no beneficiary list has been posted for this program")
	// ErrListTooLarge: the uploaded PDF exceeds the configured limit (maps to 413).
	ErrListTooLarge = errors.New("file is too large")

	errNotListProgram = errors.New("this program does not use a beneficiary list")
	errNotPDF         = errors.New("the file must be a PDF")
	errEmptyFile      = errors.New("the file is empty")

	unsafeNameChars = regexp.MustCompile(`[^\p{L}\p{N} ._()\-]+`)
)

// SetListLimitMB sets the maximum beneficiary-list PDF size in megabytes (values below 1 are ignored).
func (s *ProgramService) SetListLimitMB(mb int) {
	if mb >= 1 {
		s.maxListBytes = int64(mb) << 20
	}
}

func (s *ProgramService) listLimit() int64 {
	if s.maxListBytes > 0 {
		return s.maxListBytes
	}
	return defaultListMaxBytes
}

// ListLimitBytes is the effective upload limit; handlers use it to cap the request body.
func (s *ProgramService) ListLimitBytes() int64 { return s.listLimit() }

func sameText(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

// isRegionWide reports whether a program is not tied to one municipality.
func isRegionWide(p *models.Program) bool {
	m := strings.TrimSpace(p.Municipality)
	return m == "" || strings.EqualFold(m, "all") || strings.EqualFold(m, "all municipalities")
}

// canViewList decides who may open a program's beneficiary list. A tenant's program is visible to that
// tenant's team and approved farmers only. A platform-level program (no tenant) follows the old place rules
// for farmers, is visible to staff of a tenant in the same region only when region-wide, and to the Platform Admin.
func canViewList(u *models.User, p *models.Program) bool {
	if u.Status != models.StatusApproved {
		return false
	}
	// A region-wide program with no region at all is nationwide.
	regionMatches := strings.TrimSpace(p.Region) == "" || (strings.TrimSpace(u.Region) != "" && sameText(u.Region, p.Region))

	switch u.Role {
	case models.RoleSuperAdmin:
		return true
	case models.RoleTenantAdmin, models.RoleLGUStaff:
		if !p.TenantID.IsZero() {
			return !u.TenantID.IsZero() && u.TenantID == p.TenantID
		}
		return isRegionWide(p) && regionMatches
	case models.RoleFarmer:
		if !p.TenantID.IsZero() {
			return !u.TenantID.IsZero() && u.TenantID == p.TenantID
		}
		if isRegionWide(p) {
			return regionMatches
		}
		// Municipality names repeat across provinces, so compare the province too when both are known.
		if strings.TrimSpace(u.Municipality) == "" || !sameText(u.Municipality, p.Municipality) {
			return false
		}
		return strings.TrimSpace(u.Province) == "" || strings.TrimSpace(p.Province) == "" || sameText(u.Province, p.Province)
	}
	return false
}

// cleanListName keeps a safe display name: no path, no odd characters, bounded length, .pdf suffix.
func cleanListName(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	name = clip(strings.TrimSpace(unsafeNameChars.ReplaceAllString(name, "_")), 120)
	if name == "" || name == "." || name == ".." {
		name = "beneficiary-list.pdf"
	}
	if !strings.HasSuffix(strings.ToLower(name), ".pdf") {
		name += ".pdf"
	}
	return name
}

func (s *ProgramService) loadActorAndProgram(ctx context.Context, actorID, progID string) (*models.User, *models.Program, error) {
	aOID, err := bson.ObjectIDFromHex(actorID)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid user ID: %w", err)
	}
	pOID, err := bson.ObjectIDFromHex(progID)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid program ID: %w", err)
	}
	actor, err := s.userRepo.FindByID(ctx, aOID)
	if err != nil {
		return nil, nil, fmt.Errorf("fetch user: %w", err)
	}
	prog, err := s.progRepo.GetProgramByID(ctx, pOID)
	if err != nil {
		return nil, nil, err
	}
	return actor, prog, nil
}

func listAuditEntry(prog *models.Program, action string) models.AuditEntry {
	return models.AuditEntry{
		Action:       action,
		TargetType:   "program",
		TargetID:     prog.ID.Hex(),
		TargetLabel:  prog.Title,
		TenantID:     prog.TenantID,
		Region:       prog.Region,
		Province:     prog.Province,
		Municipality: prog.Municipality,
	}
}

// authorizeListManagement lets the Platform Admin and the team of the program's tenant (with the
// programs.manage permission) change its list. Platform-level programs are the Platform Admin's alone.
// A refusal is written to the audit trail as "denied".
func (s *ProgramService) authorizeListManagement(ctx context.Context, actor *models.User, prog *models.Program, entry models.AuditEntry) error {
	if authorize(actor, prog.TenantID, models.PermProgramsManage) == nil {
		return nil
	}
	entry.Outcome = models.AuditOutcomeDenied
	s.audit.Log(ctx, actor, entry)
	return errors.New("unauthorized to manage this program's list")
}

// UploadList stores src as the program's beneficiary-list PDF, replacing any previous one.
// The previous file is deleted only after the new one is saved, so a failed upload never leaves the
// program without a list.
func (s *ProgramService) UploadList(ctx context.Context, actorID, progID, filename string, src io.Reader) (*models.Program, error) {
	actor, prog, err := s.loadActorAndProgram(ctx, actorID, progID)
	if err != nil {
		return nil, err
	}
	action := models.AuditListUpload
	if prog.ListFile != nil {
		action = models.AuditListReplace
	}
	entry := listAuditEntry(prog, action)
	if err := s.authorizeListManagement(ctx, actor, prog, entry); err != nil {
		return nil, err
	}
	if prog.Type != models.ProgramTypeBeneficiaryList {
		return nil, errNotListProgram
	}

	limit := s.listLimit()
	tooLarge := fmt.Errorf("%w (max %d MB)", ErrListTooLarge, limit>>20)
	lr := &io.LimitedReader{R: src, N: limit + 1}

	// Sniff the content: the file name is chosen by the client and proves nothing.
	head := make([]byte, 512)
	n, err := io.ReadFull(lr, head)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return nil, err
	}
	head = head[:n]
	if n == 0 {
		return nil, errEmptyFile
	}
	if http.DetectContentType(head) != "application/pdf" {
		return nil, errNotPDF
	}

	cleanup := context.WithoutCancel(ctx)
	fileID, size, err := s.progRepo.UploadListFile(ctx, cleanListName(filename), io.MultiReader(bytes.NewReader(head), lr))
	if err != nil {
		return nil, err
	}
	if size > limit {
		_ = s.progRepo.DeleteListFile(cleanup, fileID)
		return nil, tooLarge
	}

	version := 1
	if prog.ListFile != nil {
		version = prog.ListFile.Version + 1
	}
	list := &models.ProgramList{
		FileID:     fileID,
		FileName:   cleanListName(filename),
		Size:       size,
		Version:    version,
		UploadedAt: timeNowMillis(),
		UploadedBy: actor.ID,
	}
	prev, err := s.progRepo.ReplaceList(ctx, prog.ID, list)
	if err != nil {
		_ = s.progRepo.DeleteListFile(cleanup, fileID)
		return nil, err
	}
	if prev != nil {
		if err := s.progRepo.DeleteListFile(cleanup, prev.FileID); err != nil {
			log.Printf("⚠️ could not delete replaced list file %s: %v", prev.FileID.Hex(), err)
		}
	}

	oldName := ""
	if prev != nil {
		oldName = prev.FileName
	}
	entry.Action = models.AuditListUpload
	if prev != nil {
		entry.Action = models.AuditListReplace
	}
	entry.Changes = map[string][2]string{"list": {oldName, list.FileName}}
	entry.Note = fmt.Sprintf("version %d, %d bytes", version, size)
	s.audit.Log(ctx, actor, entry)

	updated, err := s.progRepo.GetProgramByID(ctx, prog.ID)
	if err != nil {
		return nil, err
	}
	s.notifyListPosted(ctx, updated, prev != nil)
	return updated, nil
}

// OpenList opens the program's list PDF for a requester allowed to see it.
// shortcut: authorization runs before the existence check, so out-of-town farmers always get 403, never a hint about whether a list exists.
func (s *ProgramService) OpenList(ctx context.Context, requesterID, progID string) (*models.ProgramList, io.ReadCloser, error) {
	user, prog, err := s.loadActorAndProgram(ctx, requesterID, progID)
	if err != nil {
		return nil, nil, err
	}
	if !canViewList(user, prog) {
		return nil, nil, errors.New("unauthorized to view this list")
	}
	if prog.ListFile == nil {
		return nil, nil, ErrNoList
	}
	rc, err := s.progRepo.OpenListFile(ctx, prog.ListFile.FileID)
	if err != nil {
		return nil, nil, err
	}
	return prog.ListFile, rc, nil
}

// RemoveList deletes the program's list file and metadata.
func (s *ProgramService) RemoveList(ctx context.Context, actorID, progID string) error {
	actor, prog, err := s.loadActorAndProgram(ctx, actorID, progID)
	if err != nil {
		return err
	}
	entry := listAuditEntry(prog, models.AuditListRemove)
	if err := s.authorizeListManagement(ctx, actor, prog, entry); err != nil {
		return err
	}
	prev, err := s.progRepo.ClearList(ctx, prog.ID)
	if err != nil {
		return err
	}
	if prev == nil {
		return ErrNoList
	}
	if err := s.progRepo.DeleteListFile(context.WithoutCancel(ctx), prev.FileID); err != nil {
		log.Printf("⚠️ could not delete removed list file %s: %v", prev.FileID.Hex(), err)
	}
	entry.Changes = map[string][2]string{"list": {prev.FileName, ""}}
	s.audit.Log(ctx, actor, entry)
	return nil
}

// notifyListPosted tells every approved farmer who may view the list that it was posted or updated.
// shortcut: one synchronous batch insert, no queue or retry; thousands of farmers are fine, tens of thousands would need a background job.
func (s *ProgramService) notifyListPosted(ctx context.Context, prog *models.Program, replaced bool) {
	if s.notifRepo == nil {
		return
	}
	filter := bson.M{"role": models.RoleFarmer, "status": models.StatusApproved}
	if !prog.TenantID.IsZero() {
		filter["tenant_id"] = prog.TenantID
	} else {
		if r := strings.TrimSpace(prog.Region); r != "" {
			filter["region"] = ciEq(r)
		}
		if !isRegionWide(prog) {
			filter["municipality"] = ciEq(strings.TrimSpace(prog.Municipality))
		}
	}
	farmers, err := s.userRepo.FindUsers(ctx, filter)
	if err != nil {
		log.Printf("⚠️ list notification: find farmers: %v", err)
		return
	}

	title, verb := "📄 Subsidy list posted", "has been posted"
	if replaced {
		title, verb = "📄 Subsidy list updated", "has been updated"
	}
	notifs := make([]models.Notification, 0, len(farmers))
	for i := range farmers {
		if !canViewList(&farmers[i], prog) {
			continue
		}
		notifs = append(notifs, models.Notification{
			UserID:  farmers[i].ID,
			Title:   title,
			Message: fmt.Sprintf("The beneficiary list for \"%s\" %s. Check if your name is on the list.", prog.Title, verb),
			Type:    models.NotifTypeSystem,
			Link:    "/programs",
		})
	}
	if err := s.notifRepo.CreateMany(ctx, notifs); err != nil {
		log.Printf("⚠️ list notification: %v", err)
	}
}

// timeNowMillis is the current UTC time at millisecond precision (what MongoDB stores).
func timeNowMillis() time.Time { return time.Now().UTC().Truncate(time.Millisecond) }
