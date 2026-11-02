package service

import (
	"errors"

	"github.com/agriconnect/backend/internal/models"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// ErrForbidden is returned when an account may not do something. The "unauthorized to" prefix makes
// the HTTP layer answer 403 (see handler.writeError).
var ErrForbidden = errors.New("unauthorized to perform this action")

// canGovern reports whether actor may manage a record owned by tenantID: the Platform Admin may manage
// anything, a Municipal/City Admin or LGU staff member only their own tenant's records. A record with no
// tenant (platform-level content) can only be governed by the Platform Admin.
func canGovern(actor *models.User, tenantID bson.ObjectID) bool {
	if actor == nil || actor.Status != models.StatusApproved {
		return false
	}
	switch actor.Role {
	case models.RoleSuperAdmin:
		return true
	case models.RoleTenantAdmin, models.RoleLGUStaff:
		return !actor.TenantID.IsZero() && actor.TenantID == tenantID
	}
	return false
}

// ErrOtherTenant answers a request for a governed record that belongs to another tenant (or that this person may not even know
// of): the record "does not exist", so its existence is not confirmed. The HTTP layer answers 404 for it (handler.writeError).
// A record of the person's own tenant that they lack the permission for is ErrForbidden (403) as before.
var ErrOtherTenant = errors.New("not found")

// authorizeRecord is authorize for a record fetched by an id the request supplied: another tenant's record is "not found".
func authorizeRecord(actor *models.User, tenantID bson.ObjectID, perm string) error {
	if !canGovern(actor, tenantID) {
		return ErrOtherTenant
	}
	return authorize(actor, tenantID, perm)
}

// authorize is the single check used before a governed action: tenant scope plus permission.
func authorize(actor *models.User, tenantID bson.ObjectID, perm string) error {
	if !canGovern(actor, tenantID) || !models.HasPermission(actor, perm) {
		return ErrForbidden
	}
	return nil
}

// isMemberRole reports whether role is a marketplace member (not a staff or admin role).
func isMemberRole(r models.Role) bool {
	return r == models.RoleFarmer || r == models.RoleBuyer || r == models.RoleSupplier
}

// canBuy: only farmers and buyers shop in the marketplace. The Platform Admin, the municipality's team and suppliers
// regulate or sell, so they never buy, add to cart or open a chat about a listing.
func canBuy(u *models.User) bool {
	return u != nil && (u.Role == models.RoleFarmer || u.Role == models.RoleBuyer)
}

// isGovernanceRole is true for the Platform Admin, a tenant admin and LGU staff.
func isGovernanceRole(r models.Role) bool {
	return r == models.RoleSuperAdmin || r == models.RoleTenantAdmin || r == models.RoleLGUStaff
}
