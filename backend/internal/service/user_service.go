package service

import (
	"context"
	"errors"
	"fmt"
	"io"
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
	tenants *repository.TenantRepository // optional; set with SetTenantRepo
}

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
	return s.repo.FindByID(ctx, oid)
}

// GetPublicProfile retrieves non-sensitive public user info & payment receiving accounts.
func (s *UserService) GetPublicProfile(ctx context.Context, userID string) (*models.PublicUserProfile, error) {
	u, err := s.GetProfile(ctx, userID)
	if err != nil {
		return nil, err
	}

	return &models.PublicUserProfile{
		ID:              u.ID.Hex(),
		FirstName:       u.FirstName,
		LastName:        u.LastName,
		Role:            u.Role,
		Position:        u.Position,
		Phone:           u.Phone,
		Region:          u.Region,
		Province:        u.Province,
		Municipality:    u.Municipality,
		Barangay:        u.Barangay,
		Address:         u.Address,
		GCashNumber:     u.GCashNumber,
		GCashName:       u.GCashName,
		GCashQrURL:      u.GCashQrURL,
		MayaNumber:      u.MayaNumber,
		MayaName:        u.MayaName,
		MayaQrURL:       u.MayaQrURL,
		BankName:        u.BankName,
		BankAccountNo:   u.BankAccountNo,
		BankAccountName: u.BankAccountName,
		BankQrURL:       u.BankQrURL,
	}, nil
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
		update["phone"] = *req.Phone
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
	} else if !isLocationLocked {
		if req.Region != nil || req.Province != nil || req.Municipality != nil || req.Barangay != nil {
			for k, v := range staleCodes() {
				update[k] = v
			}
		}
		if req.Region != nil {
			update["region"] = *req.Region
		}
		if req.Province != nil {
			update["province"] = *req.Province
		}
		if req.Municipality != nil {
			update["municipality"] = *req.Municipality
		}
		if req.Barangay != nil {
			update["barangay"] = *req.Barangay
		}
	}

	if req.Address != nil {
		update["address"] = *req.Address
	}

	if req.GCashNumber != nil {
		update["gcash_number"] = *req.GCashNumber
	}
	if req.GCashName != nil {
		update["gcash_name"] = *req.GCashName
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
	_, r := update["region"]
	_, p := update["province"]
	_, m := update["municipality"]
	if s.tenants != nil && (r || p || m) && !models.IsStaffRole(existingUser.Role) && existingUser.Role != models.RoleSuperAdmin {
		if u, err := s.repo.FindByID(ctx, oid); err == nil {
			if t, err := s.tenants.FindByLocation(ctx, u.Region, u.Province, u.Municipality); err == nil {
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
func (s *UserService) ChangePassword(ctx context.Context, userID string, req models.ChangePasswordRequest) error {
	if req.CurrentPassword == "" || req.NewPassword == "" {
		return errors.New("current password and new password are required")
	}
	if len(req.NewPassword) < 8 {
		return errors.New("new password must be at least 8 characters")
	}

	oid, err := bson.ObjectIDFromHex(userID)
	if err != nil {
		return fmt.Errorf("invalid user ID: %w", err)
	}

	user, err := s.repo.FindByID(ctx, oid)
	if err != nil {
		return err
	}

	// Verify current password
	if !CheckPassword(req.CurrentPassword, user.Password) {
		return errors.New("current password is incorrect")
	}

	// Hash new password
	hashed, err := HashPassword(req.NewPassword)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}

	if err := s.repo.Update(ctx, oid, bson.M{"password": hashed}); err != nil {
		return err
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
	return nil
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
