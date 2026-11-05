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
	"github.com/agriconnect/backend/internal/repository"
	"github.com/agriconnect/backend/internal/scan"
	"github.com/agriconnect/backend/internal/secret"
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

// SetScanner makes uploaded beneficiary lists go through a malware scanner; without one they are not scanned.
func (s *ProgramService) SetScanner(sc scan.Scanner) { s.scanner = sc }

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

// isRegionWide reports whether a program is not tied to one municipality (by PSGC code).
func isRegionWide(p *models.Program) bool { return p.MunicipalityCode == "" }

// canViewList decides who may open a program's beneficiary list. A tenant's program is visible to that
// tenant's team and approved farmers only. A platform-level program (no tenant) follows the place rules (compared by
// PSGC code, never by spelling) for farmers, is visible to staff of a tenant in the same region only when
// region-wide, and to the Platform Admin.
func canViewList(u *models.User, p *models.Program) bool {
	if u.Status != models.StatusApproved {
		return false
	}
	if p.Status == models.ProgramStatusDraft && u.Role != models.RoleSuperAdmin && (!models.IsStaffRole(u.Role) || p.TenantID.IsZero() || u.TenantID != p.TenantID) {
		return false // an unpublished program is the owning team's (and the Platform Admin's) only
	}
	// A program with no region at all is nationwide.
	regionMatches := p.RegionCode == "" || (u.RegionCode != "" && u.RegionCode == p.RegionCode)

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
		return u.MunicipalityCode != "" && u.MunicipalityCode == p.MunicipalityCode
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
	err := authorizeRecord(actor, prog.TenantID, models.PermProgramsManage)
	if err == nil {
		return nil
	}
	entry.Outcome = models.AuditOutcomeDenied
	s.audit.Log(ctx, actor, entry)
	if errors.Is(err, ErrOtherTenant) {
		return err
	}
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
	plain, err := io.ReadAll(io.MultiReader(bytes.NewReader(head), lr))
	if err != nil {
		return nil, err
	}
	size := int64(len(plain))
	if size > limit {
		return nil, tooLarge
	}
	if s.scanner != nil { // a list that cannot be checked is not kept
		if err := s.scanner.Scan(ctx, plain); err != nil {
			if errors.Is(err, scan.ErrInfected) {
				log.Printf("⚠️ beneficiary list refused by the malware scanner (program %s)", prog.ID.Hex())
			}
			return nil, err
		}
	}
	fileID := bson.NewObjectID()
	if err := s.storeList(ctx, prog.TenantID, fileID, cleanListName(filename), plain); err != nil {
		return nil, err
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
	prev, err := s.progRepo.ReplaceList(ctx, repository.ScopeOf(actor), prog.ID, list)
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
	if !canViewList(user, prog) || !s.municipalityActive(ctx, user) {
		return nil, nil, ErrOtherTenant // anyone who may not read a list is told there is none: its existence is not confirmed
	}
	if prog.ListFile == nil {
		return nil, nil, ErrNoList
	}
	rc, err := s.readList(ctx, prog.TenantID, prog.ListFile.FileID)
	if err != nil {
		return nil, nil, err
	}
	// Every opening of a beneficiary list is recorded: it names real people.
	s.audit.Log(ctx, user, listAuditEntry(prog, models.AuditListView))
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
	prev, err := s.progRepo.ClearList(ctx, repository.ScopeOf(actor), prog.ID)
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
		if prog.RegionCode != "" {
			filter["region_code"] = prog.RegionCode
		}
		if !isRegionWide(prog) {
			filter["municipality_code"] = prog.MunicipalityCode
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

// listAAD binds a sealed list to its municipality and file, so a copy moved to another file or tenant does not open.
func listAAD(tenantID, fileID bson.ObjectID) string {
	return "list:" + tenantID.Hex() + ":" + fileID.Hex()
}

// SetRing gives the service the key ring that seals beneficiary lists (AI_KEY_ENCRYPTION_KEY).
func (s *ProgramService) SetRing(r *secret.Ring) { s.ring = r }

// storeList seals plain and stores it. Without a key ring nothing is stored: a list is never written in the clear.
func (s *ProgramService) storeList(ctx context.Context, tenantID, fileID bson.ObjectID, name string, plain []byte) error {
	if s.ring == nil {
		return errors.New("list storage is not configured (the encryption key is missing)")
	}
	sealed, err := s.ring.Seal(plain, listAAD(tenantID, fileID))
	if err != nil {
		return err
	}
	return s.progRepo.UploadListFile(ctx, tenantID, fileID, name, bytes.NewReader(sealed.Ciphertext), &repository.ListEnc{Version: sealed.Version, Nonce: sealed.Nonce})
}

// readList returns the plain PDF bytes of a stored list. Files stored before encryption existed are plain and are served
// as they are until ResealLists replaces them.
func (s *ProgramService) readList(ctx context.Context, tenantID, fileID bson.ObjectID) (io.ReadCloser, error) {
	rc, enc, err := s.progRepo.OpenListFile(ctx, tenantID, fileID)
	if err != nil {
		return nil, err
	}
	if enc == nil {
		return rc, nil
	}
	defer rc.Close()
	data, err := io.ReadAll(rc)
	if err != nil {
		return nil, err
	}
	plain, err := s.ring.Open(secret.Sealed{Ciphertext: data, Nonce: enc.Nonce, Version: enc.Version}, listAAD(tenantID, fileID))
	if err != nil {
		return nil, fmt.Errorf("open list: %w", err)
	}
	return io.NopCloser(bytes.NewReader(plain)), nil
}

// ResealLists encrypts lists stored in the clear and re-encrypts lists sealed with an older key. It returns how many it changed.
// Each list is copied to a new file first and the program is switched with a conditional update, so a list replaced in the
// meantime is not overwritten.
func (s *ProgramService) ResealLists(ctx context.Context) (int, error) {
	if s.ring == nil {
		return 0, nil
	}
	progs, err := s.progRepo.ProgramsWithLists(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, p := range progs {
		if p.ListFile == nil {
			continue
		}
		enc, err := s.openMeta(ctx, p.TenantID, p.ListFile.FileID)
		if err != nil || (enc != nil && enc.Version == s.ring.Current()) {
			continue
		}
		rc, err := s.readList(ctx, p.TenantID, p.ListFile.FileID)
		if err != nil {
			continue // its key is gone from the ring: the list must be uploaded again
		}
		plain, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			continue
		}
		newID := bson.NewObjectID()
		if err := s.storeList(ctx, p.TenantID, newID, p.ListFile.FileName, plain); err != nil {
			return n, err
		}
		swapped, err := s.progRepo.SwapListFile(ctx, p.ID, p.ListFile.FileID, newID)
		if err != nil || !swapped {
			_ = s.progRepo.DeleteListFile(ctx, newID)
			if err != nil {
				return n, err
			}
			continue
		}
		_ = s.progRepo.DeleteListFile(ctx, p.ListFile.FileID)
		n++
	}
	return n, nil
}

// openMeta reads a stored list's encryption state without keeping the file open.
func (s *ProgramService) openMeta(ctx context.Context, tenantID, fileID bson.ObjectID) (*repository.ListEnc, error) {
	rc, enc, err := s.progRepo.OpenListFile(ctx, tenantID, fileID)
	if err != nil {
		return nil, err
	}
	_ = rc.Close()
	return enc, nil
}
