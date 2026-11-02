package repository

import (
	"github.com/agriconnect/backend/internal/models"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// Scope says whose records a repository call may touch. The methods that change or reveal a municipality's governed records
// (programs, applications, prices, guides, beneficiary lists) take one as their first argument after ctx and add it to the query,
// so even a service that forgot its own check cannot read or change another tenant's document: the filter simply does not match.
//
// A Scope is built from the signed-in person's stored account (ScopeOf), from a record the service has already authorised the
// person for (TenantScope), or explicitly for work that is not on anyone's behalf (SystemScope: startup migrations and jobs;
// PublicScope: pages anyone may read). There is no zero-value scope that matches everything.
type Scope struct {
	kind   scopeKind
	tenant bson.ObjectID
}

type scopeKind uint8

const (
	scopeNone     scopeKind = iota // matches nothing: the zero value, and what a person with no governing role gets
	scopeTenant                    // one municipality's records
	scopePlatform                  // every record: only the Platform Admin, a named system task, or a public read
)

// ScopeOf is the scope of a signed-in person: the Platform Admin reaches every record, a Municipal/City Admin or LGU staff member
// their own tenant's, and anyone else (a member, a person without a tenant) nothing.
func ScopeOf(u *models.User) Scope {
	if u == nil || u.Status != models.StatusApproved {
		return Scope{}
	}
	switch u.Role {
	case models.RoleSuperAdmin:
		return Scope{kind: scopePlatform}
	case models.RoleTenantAdmin, models.RoleLGUStaff:
		return TenantScope(u.TenantID)
	}
	return Scope{}
}

// TenantScope is one municipality's records. The zero id matches nothing, never "records without a tenant".
func TenantScope(id bson.ObjectID) Scope {
	if id.IsZero() {
		return Scope{}
	}
	return Scope{kind: scopeTenant, tenant: id}
}

// SystemScope is for work no person asked for (a startup migration, a daily job). why names it, which makes every use greppable.
func SystemScope(why string) Scope {
	if why == "" {
		return Scope{}
	}
	return Scope{kind: scopePlatform}
}

// PublicScope is for reads that anyone may make by design (a published program, for instance).
func PublicScope() Scope { return Scope{kind: scopePlatform} }

// Platform reports whether the scope reaches every record.
func (s Scope) Platform() bool { return s.kind == scopePlatform }

// Filter returns extra restricted to the scope: a tenant scope adds the tenant, a platform scope adds nothing, and the empty scope adds
// a condition no document satisfies.
func (s Scope) Filter(extra bson.M) bson.M {
	out := bson.M{}
	for k, v := range extra {
		out[k] = v
	}
	switch s.kind {
	case scopeTenant:
		out["tenant_id"] = s.tenant
	case scopePlatform:
	default:
		out["tenant_id"] = bson.M{"$in": bson.A{}} // nothing
	}
	return out
}
