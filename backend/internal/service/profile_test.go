package service

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

type profEnv struct {
	*auditEnv
	svc    *ProfileService
	comm   *CommunityService
	social *repository.SocialRepository
}

func newProfEnv(t *testing.T) *profEnv {
	t.Helper()
	e := newAuditEnv(t)
	posts := repository.NewCommunityRepository(e.db)
	comm := NewCommunityService(posts, e.users, repository.NewNotificationRepository(e.db))
	social := repository.NewSocialRepository(e.db)
	svc := NewProfileService(e.users, comm, posts)
	svc.SetSocial(social)
	svc.SetOffers(repository.NewProduceRepository(e.db), repository.NewSupplyRepository(e.db))
	svc.SetAudit(e.audit)
	comm.SetSocial(social)
	e.chat.SetSocial(social)
	return &profEnv{auditEnv: e, comm: comm, svc: svc, social: social}
}

func (p *profEnv) member(email, first string, role models.Role, tenant *models.Tenant) *models.User {
	p.t.Helper()
	u := p.mk(email, first, role, models.StatusApproved, region, province, "Malaybalay")
	return p.place(u, tenant, nil)
}

func (p *profEnv) setProfile(u *models.User, pr models.UserProfile) {
	p.t.Helper()
	if err := p.users.Update(p.ctx, u.ID, bson.M{"profile": pr}); err != nil {
		p.t.Fatal(err)
	}
}

func (p *profEnv) view(viewer, target *models.User) (*models.PublicProfile, error) {
	return p.svc.Get(p.ctx, viewer.ID.Hex(), target.ID.Hex())
}

// Whatever else the user record holds, nothing private reaches another person.
func TestPublicProfileHasNoPrivateFields(t *testing.T) {
	e := newProfEnv(t)
	owner := e.member("owner@x.com", "Olive", models.RoleFarmer, e.tenantA)
	if err := e.users.Update(e.ctx, owner.ID, bson.M{
		"phone": "09171234567", "address": "Secret Street 9", "gcash_number": "09998887777", "maya_number": "09112223333", "bank_account_no": "1234567890123",
		"gcash_qr_url": "/uploads/qr.png", "barangay": "Casisang",
	}); err != nil {
		t.Fatal(err)
	}
	e.setProfile(owner, models.UserProfile{Headline: "Rice farmer", Bio: "I grow rice.", Crops: []string{"Rice"}})
	viewer := e.member("viewer@x.com", "Vera", models.RoleBuyer, e.tenantB)

	p, err := e.view(viewer, owner)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(p)
	out := strings.ToLower(string(b))
	for _, secret := range []string{"owner@x.com", "09171234567", "secret street", "09998887777", "09112223333", "1234567890123", "qr.png", "casisang", "password", "gcash", "maya", "bank", "tenantid", "permissions", "rsbsa", "email", "phone", "address", "status"} {
		if strings.Contains(out, secret) {
			t.Errorf("the public profile contains %q: %s", secret, b)
		}
	}
	if p.Headline != "Rice farmer" || p.Bio != "I grow rice." || len(p.Crops) != 1 || p.Municipality == "" || p.IsMe || p.Settings != nil {
		t.Errorf("profile: %s", b)
	}
}

func TestOnlyApprovedAccountsSeeApprovedProfiles(t *testing.T) {
	e := newProfEnv(t)
	owner := e.member("o@x.com", "Olive", models.RoleFarmer, e.tenantA)
	pending := e.mk("p@x.com", "Pat", models.RoleFarmer, models.StatusPending, region, province, "Malaybalay")

	// a viewer who is not approved, or an unknown id, learns nothing
	if _, err := e.svc.Get(e.ctx, pending.ID.Hex(), owner.ID.Hex()); !errors.Is(err, ErrForbidden) {
		t.Errorf("pending viewer: %v", err)
	}
	if _, err := e.svc.Get(e.ctx, "not-an-id", owner.ID.Hex()); !errors.Is(err, ErrForbidden) {
		t.Errorf("bad viewer: %v", err)
	}
	viewer := e.member("v@x.com", "Vera", models.RoleBuyer, e.tenantA)
	for status, u := range map[string]*models.User{
		models.StatusPending:   pending,
		models.StatusRejected:  e.mk("r@x.com", "Rae", models.RoleFarmer, models.StatusRejected, region, province, "Malaybalay"),
		models.StatusSuspended: e.mk("s@x.com", "Sue", models.RoleFarmer, models.StatusSuspended, region, province, "Malaybalay"),
	} {
		if _, err := e.view(viewer, u); !errors.Is(err, ErrProfileNotFound) {
			t.Errorf("%s account: %v", status, err)
		}
		if _, err := e.svc.Posts(e.ctx, viewer.ID.Hex(), u.ID.Hex(), "", 10); !errors.Is(err, ErrProfileNotFound) {
			t.Errorf("%s account posts: %v", status, err)
		}
	}
	for _, id := range []string{"nope", bson.NewObjectID().Hex()} {
		if _, err := e.svc.Get(e.ctx, viewer.ID.Hex(), id); !errors.Is(err, ErrProfileNotFound) {
			t.Errorf("id %q: %v", id, err)
		}
	}
}

func TestMunicipalityOnlyProfiles(t *testing.T) {
	e := newProfEnv(t)
	owner := e.member("o@x.com", "Olive", models.RoleFarmer, e.tenantA)
	e.setProfile(owner, models.UserProfile{Headline: "Hello", Visibility: models.ProfileVisibilityMunicipality})
	sameTown := e.member("same@x.com", "Sam", models.RoleBuyer, e.tenantA)
	otherTown := e.member("other@x.com", "Otto", models.RoleBuyer, e.tenantB)

	if _, err := e.view(sameTown, owner); err != nil {
		t.Errorf("same municipality: %v", err)
	}
	if _, err := e.view(owner, owner); err != nil {
		t.Errorf("owner: %v", err)
	}
	if _, err := e.view(e.super, owner); err != nil {
		t.Errorf("Platform Admin: %v", err)
	}
	if _, err := e.view(otherTown, owner); !errors.Is(err, ErrProfileNotFound) {
		t.Errorf("another municipality: %v", err)
	}
	if _, err := e.svc.Posts(e.ctx, otherTown.ID.Hex(), owner.ID.Hex(), "", 10); !errors.Is(err, ErrProfileNotFound) {
		t.Errorf("another municipality's posts: %v", err)
	}
	// the default is every member
	e.setProfile(owner, models.UserProfile{Headline: "Hello"})
	if _, err := e.view(otherTown, owner); err != nil {
		t.Errorf("default visibility: %v", err)
	}
}

func TestBarangayIsShownOnlyWhenTheOwnerAllowsIt(t *testing.T) {
	e := newProfEnv(t)
	owner := e.member("o@x.com", "Olive", models.RoleFarmer, e.tenantA)
	if err := e.users.Update(e.ctx, owner.ID, bson.M{"barangay": "Casisang"}); err != nil {
		t.Fatal(err)
	}
	viewer := e.member("v@x.com", "Vera", models.RoleBuyer, e.tenantA)
	if p, _ := e.view(viewer, owner); p.Barangay != "" {
		t.Errorf("barangay shown by default: %q", p.Barangay)
	}
	e.setProfile(owner, models.UserProfile{ShowBarangay: true})
	if p, _ := e.view(viewer, owner); p.Barangay != "Casisang" {
		t.Errorf("barangay not shown when allowed: %q", p.Barangay)
	}
}

// Staff show a name, a photo, a job title and a municipality: nothing they might have written, and no editing.
func TestStaffAndPlatformAdminProfilesAreMinimal(t *testing.T) {
	e := newProfEnv(t)
	viewer := e.member("v@x.com", "Vera", models.RoleBuyer, e.tenantB)
	if err := e.users.Update(e.ctx, e.staffA.ID, bson.M{"position": "Municipal Agriculturist", "phone": "0917", "barangay": "Casisang"}); err != nil {
		t.Fatal(err)
	}
	e.setProfile(e.staffA, models.UserProfile{Headline: "SECRET-HEADLINE", Bio: "SECRET-BIO", Crops: []string{"SECRET-CROP"}, ShowBarangay: true})
	p, err := e.view(viewer, e.staffA)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(p)
	if p.Position != "Municipal Agriculturist" || p.Municipality == "" || strings.Contains(string(b), "SECRET") || p.Barangay != "" || strings.Contains(string(b), "0917") {
		t.Errorf("staff profile: %s", b)
	}
	if err := e.users.Update(e.ctx, e.super.ID, bson.M{"municipality": "Somewhere", "province": "Elsewhere", "position": "Boss"}); err != nil {
		t.Fatal(err)
	}
	sp, err := e.view(viewer, e.super)
	if err != nil || sp.Municipality != "" || sp.Province != "" || sp.Position != "" || sp.Headline != "" || sp.Role != models.RoleSuperAdmin {
		t.Errorf("Platform Admin profile: %+v %v", sp, err)
	}
	h := "x"
	if _, err := e.svc.Update(e.ctx, e.staffA.ID.Hex(), models.UpdatePublicProfileRequest{Headline: &h}); err == nil {
		t.Error("staff edited a profile")
	}
	if _, err := e.svc.Update(e.ctx, e.super.ID.Hex(), models.UpdatePublicProfileRequest{Headline: &h}); err == nil {
		t.Error("the Platform Admin edited a profile")
	}
}

func TestEditingYourOwnProfile(t *testing.T) {
	e := newProfEnv(t)
	me := e.member("me@x.com", "Mia", models.RoleFarmer, e.tenantA)
	other := e.member("other@x.com", "Otto", models.RoleFarmer, e.tenantA)

	long := strings.Repeat("h", 200)
	bio := "Line one\x00\x07 with control\r\n\r\n\r\n\r\nLine two   \n" + strings.Repeat("b", 600)
	crops := []string{"Rice", "rice", " Corn ", "", strings.Repeat("c", 80)}
	vis := models.ProfileVisibilityMunicipality
	show := true
	p, err := e.svc.Update(e.ctx, me.ID.Hex(), models.UpdatePublicProfileRequest{Headline: &long, Bio: &bio, Crops: &crops, ShowBarangay: &show, Visibility: &vis})
	if err != nil {
		t.Fatal(err)
	}
	if len([]rune(p.Headline)) != 80 || len([]rune(p.Bio)) != 500 || strings.ContainsAny(p.Bio, "\x00\x07\r") || strings.Contains(p.Bio, "\n\n\n") || !strings.HasPrefix(p.Bio, "Line one with control\n\nLine two\n") {
		t.Errorf("text not cleaned: headline %d, bio %q", len(p.Headline), p.Bio[:60])
	}
	if len(p.Crops) != 3 || p.Crops[0] != "Rice" || p.Crops[1] != "Corn" || len([]rune(p.Crops[2])) != 30 {
		t.Errorf("crops: %v", p.Crops)
	}
	if p.Settings == nil || !p.Settings.ShowBarangay || p.Settings.Visibility != vis || !p.IsMe {
		t.Errorf("settings: %+v", p.Settings)
	}
	// others never get the settings, and cannot change mine (the request carries no user id)
	op, _ := e.view(other, me)
	if op.Settings != nil {
		t.Error("settings sent to another person")
	}
	before, _ := e.view(me, me)
	nh := "hijack"
	if _, err := e.svc.Update(e.ctx, other.ID.Hex(), models.UpdatePublicProfileRequest{Headline: &nh}); err != nil {
		t.Fatal(err)
	}
	after, _ := e.view(me, me)
	if after.Headline != before.Headline {
		t.Error("another person's edit changed my profile")
	}
	// validation
	many := []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11"}
	bad := "everyone-and-their-dog"
	for name, req := range map[string]models.UpdatePublicProfileRequest{
		"too many crops": {Crops: &many}, "unknown visibility": {Visibility: &bad},
	} {
		if _, err := e.svc.Update(e.ctx, me.ID.Hex(), req); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	// a partial update leaves the rest alone
	only := "New headline"
	p, _ = e.svc.Update(e.ctx, me.ID.Hex(), models.UpdatePublicProfileRequest{Headline: &only})
	if p.Headline != "New headline" || len(p.Crops) != 3 || p.Settings.Visibility != vis {
		t.Errorf("partial update: %+v", p)
	}
}

func TestProfilePostsArePaged(t *testing.T) {
	e := newProfEnv(t)
	owner := e.member("o@x.com", "Olive", models.RoleFarmer, e.tenantA)
	viewer := e.member("v@x.com", "Vera", models.RoleBuyer, e.tenantB)
	for _, body := range []string{"one", "two", "three"} {
		if _, err := e.comm.CreatePost(e.ctx, owner.ID.Hex(), models.CreatePostRequest{Title: body, Body: body, Category: "general"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.comm.CreatePost(e.ctx, viewer.ID.Hex(), models.CreatePostRequest{Title: "not mine", Body: "not mine", Category: "general"}); err != nil {
		t.Fatal(err)
	}
	first, err := e.svc.Posts(e.ctx, viewer.ID.Hex(), owner.ID.Hex(), "", 2)
	if err != nil || len(first) != 2 || first[0].Body != "three" || first[1].Body != "two" {
		t.Fatalf("first page: %v %+v", err, first)
	}
	next, err := e.svc.Posts(e.ctx, viewer.ID.Hex(), owner.ID.Hex(), first[1].ID.Hex(), 2)
	if err != nil || len(next) != 1 || next[0].Body != "one" {
		t.Fatalf("second page: %v %+v", err, next)
	}
	if _, err := e.svc.Posts(e.ctx, viewer.ID.Hex(), owner.ID.Hex(), "garbage", 2); err == nil {
		t.Error("a bad cursor was accepted")
	}
	if p, _ := e.view(viewer, owner); p.PostCount != 3 {
		t.Errorf("post count: %d", p.PostCount)
	}
}

// A member who never filled anything in gets empty lists (not null) in their own settings: the edit form reads them as lists.
func TestOwnSettingsAreListsEvenWhenEmpty(t *testing.T) {
	e := newProfEnv(t)
	fresh := e.member("fresh@x.com", "Fran", models.RoleFarmer, e.tenantA)
	p, err := e.svc.Get(e.ctx, fresh.ID.Hex(), "me")
	if err != nil || p.Settings == nil {
		t.Fatalf("settings: %v %+v", err, p)
	}
	b, _ := json.Marshal(p.Settings)
	if !strings.Contains(string(b), `"crops":[]`) || !strings.Contains(string(b), `"openTo":[]`) {
		t.Errorf("settings JSON: %s", b)
	}
}
