package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"path/filepath"
	"strings"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"github.com/agriconnect/backend/internal/storage"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// UserService handles user profile business logic.
type UserService struct {
	repo    *repository.UserRepository
	storage storage.StorageService
	audit   *AuditService
	policy  PasswordPolicy
	uploadURLs
	private  *PrivateFileService // payment pictures; nil only in tests that do not use them
	sessions interface {
		SessionRevoker
		StartSession(ctx context.Context, userID string) (*models.AuthResponse, error)
	} // optional; set with SetSessions
	tenants *repository.TenantRepository                                // optional; set with SetTenantRepo
	related func(ctx context.Context, a, b bson.ObjectID) (bool, error) // optional; set with SetRelations
}

// SetSessions makes a password change end every session, then start a new one on the device that changed it.
func (s *UserService) SetSessions(m interface {
	SessionRevoker
	StartSession(ctx context.Context, userID string) (*models.AuthResponse, error)
}) {
	s.sessions = m
}

// SetPasswordPolicy installs the breached-password check used by ChangePassword.
func (s *UserService) SetPasswordPolicy(p PasswordPolicy) { s.policy = p }

// SetTenantRepo lets a not-yet-approved member's tenant follow the place they correct on their profile.
func (s *UserService) SetTenantRepo(t *repository.TenantRepository) { s.tenants = t }

// NewUserService creates a new UserService.
func NewUserService(repo *repository.UserRepository, storage storage.StorageService, audit *AuditService) *UserService {
	return &UserService{repo: repo, storage: storage, audit: audit}
}

// GetProfile retrieves a user profile by ID.
func (s *UserService) GetProfile(ctx context.Context, userID string) (*models.User, error) {
	oid, err := bson.ObjectIDFromHex(userID)
	if err != nil {
		return nil, fmt.Errorf("invalid user ID: %w", err)
	}
	u, err := s.repo.FindByID(ctx, oid)
	if err == nil {
		u.FillDerived()
	}
	return u, err
}

// SetRelations tells the service how to tell whether two people are the two sides of an order (produce or supply).
func (s *UserService) SetRelations(produce *repository.ProduceRepository, supply *repository.SupplyRepository) {
	s.related = func(ctx context.Context, a, b bson.ObjectID) (bool, error) {
		if ok, err := produce.HasTransactionBetween(ctx, a, b); err != nil || ok {
			return ok, err
		}
		return supply.HasOrderBetween(ctx, a, b)
	}
}

// GetPublicProfile is what the order and checkout screens know about a seller or a buyer. Contact and payment details go only to the
// person themselves and to the other side of an order with them. Before any order, a farmer or buyer shopping from a farmer or supplier
// learns only the name, the place and which payment methods are accepted (no numbers, no QR codes, no phone, no address). Everyone else
// gets "not found", exactly like an unknown id or an account that is not approved.
func (s *UserService) GetPublicProfile(ctx context.Context, viewerID, targetID string) (*models.PublicUserProfile, error) {
	viewer, err := s.GetProfile(ctx, viewerID)
	if err != nil || viewer.Status != models.StatusApproved {
		return nil, ErrProfileNotFound
	}
	u, err := s.GetProfile(ctx, targetID)
	if err != nil || u.Status != models.StatusApproved {
		return nil, ErrProfileNotFound
	}
	full := viewer.ID == u.ID
	if !full && s.related != nil {
		if full, err = s.related(ctx, viewer.ID, u.ID); err != nil {
			return nil, err
		}
	}
	if !full && !(canBuy(viewer) && (u.Role == models.RoleFarmer || u.Role == models.RoleSupplier)) {
		return nil, ErrProfileNotFound
	}
	p := &models.PublicUserProfile{
		ID: u.ID.Hex(), FirstName: u.FirstName, LastName: u.LastName, Role: u.Role, Position: u.Position,
		Region: u.Region, Province: u.Province, Municipality: u.Municipality,
		HasGCash: u.GCashNumber != "" || u.GCashQrURL != "", HasMaya: u.MayaNumber != "" || u.MayaQrURL != "", HasBank: u.BankAccountNo != "" || u.BankQrURL != "",
	}
	if !full {
		return p, nil
	}
	p.Phone, p.Barangay, p.Address = u.Phone, u.Barangay, u.Address
	p.GCashNumber, p.GCashName, p.GCashQrURL = u.GCashNumber, u.GCashName, u.GCashQrURL
	p.MayaNumber, p.MayaName, p.MayaQrURL = u.MayaNumber, u.MayaName, u.MayaQrURL
	p.BankName, p.BankAccountNo, p.BankAccountName, p.BankQrURL = u.BankName, u.BankAccountNo, u.BankAccountName, u.BankQrURL
	return p, nil
}

// UpdateProfile updates the user's profile fields.
func (s *UserService) UpdateProfile(ctx context.Context, userID string, req models.UpdateProfileRequest) (*models.User, error) {
	oid, err := bson.ObjectIDFromHex(userID)
	if err != nil {
		return nil, fmt.Errorf("invalid user ID: %w", err)
	}

	existingUser, err := s.repo.FindByID(ctx, oid)
	if err != nil {
		return nil, fmt.Errorf("user not found: %w", err)
	}

	update := bson.M{}
	if req.FirstName != nil {
		update["first_name"] = *req.FirstName
	}
	if req.LastName != nil {
		update["last_name"] = *req.LastName
	}
	if req.Phone != nil {
		phone, err := normalizePhone(*req.Phone)
		if err != nil {
			return nil, err
		}
		if phone != "" {
			if other, err := s.repo.FindByPhone(ctx, phone); err == nil && other.ID != oid {
				return nil, ErrPhoneTaken
			}
		}
		update["phone"] = phone
	}
	// A Municipal/City Admin keeps their own job title; other staff titles are set by their admin.
	if req.Position != nil && existingUser.Role == models.RoleTenantAdmin {
		update["position"] = clean(*req.Position, maxPositionLen)
	}

	// Jurisdiction Locking Rule:
	// If an account in any role (except SuperAdmin) is already approved (or active verified account),
	// their official jurisdiction (Region, Province, Municipality, Barangay) is locked and cannot be changed by the user.
	isApproved := (existingUser.Status == models.StatusApproved || existingUser.Status == "" || existingUser.IsVerified) &&
		existingUser.Status != models.StatusPending && existingUser.Status != models.StatusRejected
	isLocationLocked := isApproved && existingUser.Role != models.RoleSuperAdmin

	// A tenant's team (Municipal/City Admin and LGU staff) has its jurisdiction locked to the tenant to prevent
	// data leaks. Barangay is cleared for them since their jurisdiction covers the entire Municipality.
	if models.IsStaffRole(existingUser.Role) {
		update["barangay"] = "" // LGU Staff represents the entire Municipality, no specific barangay
	} else if !isLocationLocked && req.LocationCode != nil && strings.TrimSpace(*req.LocationCode) != "" {
		loc, err := locate(*req.LocationCode)
		if err != nil {
			return nil, err
		}
		for k, v := range locationUpdate(loc) {
			update[k] = v
		}
	}
	// A place is only ever changed by choosing it from the PSGC list (locationCode); free-text place fields are ignored.

	if req.Address != nil {
		update["address"] = *req.Address
	}

	if req.GCashNumber != nil {
		update["gcash_number"] = *req.GCashNumber
	}
	if req.GCashName != nil {
		update["gcash_name"] = *req.GCashName
	}
	for _, q := range []struct {
		in       *string
		existing string
	}{{req.GCashQrURL, existingUser.GCashQrURL}, {req.MayaQrURL, existingUser.MayaQrURL}, {req.BankQrURL, existingUser.BankQrURL}} {
		if q.in == nil {
			continue
		}
		u, err := privatePicture(ctx, s.private, s.uploadURLs, userID, KindPaymentQR, *q.in, q.existing)
		if err != nil {
			return nil, err
		}
		*q.in = u
	}
	if req.GCashQrURL != nil {
		update["gcash_qr_url"] = *req.GCashQrURL
	}
	if req.MayaNumber != nil {
		update["maya_number"] = *req.MayaNumber
	}
	if req.MayaName != nil {
		update["maya_name"] = *req.MayaName
	}
	if req.MayaQrURL != nil {
		update["maya_qr_url"] = *req.MayaQrURL
	}
	if req.BankName != nil {
		update["bank_name"] = *req.BankName
	}
	if req.BankAccountNo != nil {
		update["bank_account_no"] = *req.BankAccountNo
	}
	if req.BankAccountName != nil {
		update["bank_account_name"] = *req.BankAccountName
	}
	if req.BankQrURL != nil {
		update["bank_qr_url"] = *req.BankQrURL
	}

	if len(update) == 0 {
		return s.repo.FindByID(ctx, oid)
	}

	if err := s.repo.Update(ctx, oid, update); err != nil {
		return nil, err
	}

	// A pending member who corrected their place belongs to that place's tenant (or to none).
	_, moved := update["municipality_code"]
	if s.tenants != nil && moved && !models.IsStaffRole(existingUser.Role) && existingUser.Role != models.RoleSuperAdmin {
		if u, err := s.repo.FindByID(ctx, oid); err == nil {
			if t, err := s.tenants.FindByMunicipalityCode(ctx, u.MunicipalityCode); err == nil {
				_ = s.repo.Update(ctx, oid, bson.M{"tenant_id": t.ID})
			} else if !u.TenantID.IsZero() {
				_ = s.repo.Unset(ctx, oid, "tenant_id")
			}
		}
	}

	return s.repo.FindByID(ctx, oid)
}

// UploadPhoto saves a profile photo using the configured storage service and updates the user's photo URL.
func (s *UserService) UploadPhoto(ctx context.Context, userID string, filename string, file io.Reader) (*models.User, error) {
	oid, err := bson.ObjectIDFromHex(userID)
	if err != nil {
		return nil, fmt.Errorf("invalid user ID: %w", err)
	}

	// Generate unique filename
	ext := filepath.Ext(filename)
	if ext == "" {
		ext = ".jpg"
	}
	newName := fmt.Sprintf("%s_%d%s", userID, time.Now().UnixNano(), strings.ToLower(ext))

	// Detect content type from extension
	contentType := "image/jpeg"
	switch strings.ToLower(ext) {
	case ".png":
		contentType = "image/png"
	case ".webp":
		contentType = "image/webp"
	case ".gif":
		contentType = "image/gif"
	}

	// Upload via storage service (local disk or Cloudflare R2)
	photoURL, err := s.storage.Upload(ctx, newName, contentType, file)
	if err != nil {
		return nil, fmt.Errorf("upload photo: %w", err)
	}

	// Update user record
	if err := s.repo.Update(ctx, oid, bson.M{"photo_url": photoURL}); err != nil {
		return nil, err
	}

	return s.repo.FindByID(ctx, oid)
}

// ChangePassword verifies the current password and updates to the new one.
func (s *UserService) ChangePassword(ctx context.Context, userID string, req models.ChangePasswordRequest) (*models.AuthResponse, error) {
	if req.CurrentPassword == "" || req.NewPassword == "" {
		return nil, errors.New("current password and new password are required")
	}
	oid, err := bson.ObjectIDFromHex(userID)
	if err != nil {
		return nil, fmt.Errorf("invalid user ID: %w", err)
	}

	user, err := s.repo.FindByID(ctx, oid)
	if err != nil {
		return nil, err
	}

	// Verify current password
	if !CheckPassword(req.CurrentPassword, user.Password) {
		return nil, errors.New("current password is incorrect")
	}

	if err := s.policy.Check(ctx, user.Role, req.NewPassword, user.Email, user.FirstName, user.LastName); err != nil {
		return nil, err
	}

	// Hash new password
	hashed, err := HashPassword(req.NewPassword)
	if err != nil {
		return nil, fmt.Errorf("hash password: %w", err)
	}

	if err := s.repo.Update(ctx, oid, bson.M{"password": hashed, "must_change_password": false}); err != nil {
		return nil, err
	}
	var session *models.AuthResponse
	if s.sessions != nil {
		// every session ends, including this one; a fresh one starts so the person stays signed in on this device
		if err := s.sessions.RevokeUserSessions(ctx, oid, "password changed"); err != nil {
			log.Printf("⚠️  %v", err)
		} else if session, err = s.sessions.StartSession(ctx, userID); err != nil {
			log.Printf("⚠️  %v", err)
		}
	}
	if isPrivileged(user.Role) {
		s.audit.Log(ctx, user, models.AuditEntry{
			Action:       models.AuditPasswordChange,
			TargetType:   "session",
			TargetID:     user.ID.Hex(),
			TargetLabel:  user.Email,
			Region:       user.Region,
			Province:     user.Province,
			Municipality: user.Municipality,
		})
	}
	return session, nil
}

// ListSupportContacts returns the approved support accounts the caller may contact: the Platform Admin,
// plus the admins and staff of the caller's own tenant. A tenant's staff are never listed to other tenants.
// roleFilter "lgu_staff" means the municipality's team (its admins and staff).
func (s *UserService) ListSupportContacts(ctx context.Context, currentUserID string, roleFilter string) ([]models.User, error) {
	currentUID, err := bson.ObjectIDFromHex(currentUserID)
	if err != nil {
		return nil, errors.New("invalid user ID")
	}
	me, err := s.repo.FindByID(ctx, currentUID)
	if err != nil {
		return nil, err
	}

	roles := []models.Role{models.RoleSuperAdmin, models.RoleTenantAdmin, models.RoleLGUStaff}
	switch roleFilter {
	case "":
	case string(models.RoleLGUStaff):
		roles = []models.Role{models.RoleTenantAdmin, models.RoleLGUStaff}
	case string(models.RoleSuperAdmin), string(models.RoleTenantAdmin):
		roles = []models.Role{models.Role(roleFilter)}
	default:
		return []models.User{}, nil
	}

	filter := bson.M{
		"role":              bson.M{"$in": roles},
		"_id":               bson.M{"$ne": currentUID},
		"status":            models.StatusApproved,
		"must_set_password": bson.M{"$ne": true},
	}
	if me.Role != models.RoleSuperAdmin {
		scope := []bson.M{{"role": models.RoleSuperAdmin}}
		if !me.TenantID.IsZero() {
			scope = append(scope, bson.M{"role": bson.M{"$in": []models.Role{models.RoleTenantAdmin, models.RoleLGUStaff}}, "tenant_id": me.TenantID})
		}
		filter["$or"] = scope
	}
	return s.repo.FindUsers(ctx, filter)
}

// SetPrivateFiles makes payment pictures private (see PrivateFileService).
func (s *UserService) SetPrivateFiles(p *PrivateFileService) { s.private = p }
