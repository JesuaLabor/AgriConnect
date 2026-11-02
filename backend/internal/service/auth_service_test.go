package service

import (
	"context"
	"testing"

	"github.com/agriconnect/backend/internal/models"
)

// Validation runs before any repository access, so a nil repo is safe here.
func TestRegisterRejectsBadInput(t *testing.T) {
	s := &AuthService{}
	ok := models.RegisterRequest{Email: "a@b.co", Password: "a long enough phrase", Role: models.RoleFarmer, FirstName: "A", LastName: "B"}

	cases := map[string]func(*models.RegisterRequest){
		"super_admin role": func(r *models.RegisterRequest) { r.Role = models.RoleSuperAdmin },
		"unknown role":     func(r *models.RegisterRequest) { r.Role = "root" },
		"bad email":        func(r *models.RegisterRequest) { r.Email = "notanemail" },
		"empty email":      func(r *models.RegisterRequest) { r.Email = "  " },
		"short password":   func(r *models.RegisterRequest) { r.Password = "short" },
		"missing name":     func(r *models.RegisterRequest) { r.FirstName = "" },
	}
	for name, mutate := range cases {
		req := ok
		mutate(&req)
		if _, err := s.Register(context.Background(), req); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestSeedSuperAdminSkipsWithoutCredentials(t *testing.T) {
	// nil repo would panic if seeding were attempted.
	if _, err := (&AuthService{}).SeedSuperAdmin(context.Background(), "", ""); err != nil {
		t.Fatal(err)
	}
}
