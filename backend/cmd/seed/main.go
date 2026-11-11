// Command seed fills a LOCAL development API with a small, reproducible demo world: two municipalities with their admins,
// staff of every preset, farmers, buyers and suppliers (some still pending), a crop catalog with 30 days of prices,
// programs, applications, produce listings, supplies, community posts, guides and a member report.
//
// It only talks to the running API (the same calls the web app makes), so every record is validated, tenant-scoped and
// audited exactly as in real use. The data is fake: generated names, @demo.test addresses, a fresh random password per run
// printed once at the end. The places are real (the PSGC list), chosen from Bukidnon.
//
//	go run ./cmd/seed -admin-email you@x.com -admin-password '...'        # the Platform Admin the API was started with
//
// Safety: it refuses any API that is not on this machine (localhost, 127.0.0.1) unless -i-know-this-is-not-production is given (and always when APP_ENV=production), and it does nothing
// when the places already have tenants. To start over, drop the development database and restart the API.
package main

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/pquerna/otp/totp"
)

const bukidnon = "1001300000" // PSGC code of the province of Bukidnon

type seeder struct {
	api      string
	hc       *http.Client
	password string
	accounts [][3]string // role, email, note
}

func main() {
	api := flag.String("api", "http://localhost:8080", "base URL of the running API")
	email := flag.String("admin-email", os.Getenv("SEED_ADMIN_EMAIL"), "Platform Admin email (the API's SEED_ADMIN_EMAIL)")
	pass := flag.String("admin-password", os.Getenv("SEED_ADMIN_PASSWORD"), "Platform Admin password (the API's SEED_ADMIN_PASSWORD)")
	places := flag.String("places", "City of Valencia,City of Malaybalay", "two cities or municipalities of Bukidnon, by their official PSGC names, comma separated")
	totpSecret := flag.String("admin-totp-secret", os.Getenv("SEED_ADMIN_TOTP_SECRET"), "the Platform Admin's authenticator secret (shown as text when they set up two-step sign-in)")
	notProd := flag.Bool("i-know-this-is-not-production", false, "allow an API that is not on this machine (a throwaway test environment ONLY: the demo accounts all share one generated password)")
	flag.Parse()

	if os.Getenv("APP_ENV") == "production" {
		fmt.Fprintln(os.Stderr, "seed: refusing to run with APP_ENV=production: demo accounts with a shared password must never exist on a real deployment")
		os.Exit(1)
	}
	if err := run(*api, *email, *pass, *totpSecret, *places, *notProd); err != nil {
		fmt.Fprintln(os.Stderr, "seed:", err)
		os.Exit(1)
	}
}

func run(api, adminEmail, adminPass, adminTOTP, places string, notProd bool) error {
	u, err := url.Parse(api)
	if err != nil || u.Host == "" {
		return fmt.Errorf("invalid -api %q", api)
	}
	if h := u.Hostname(); !notProd && h != "localhost" && h != "127.0.0.1" && h != "::1" {
		return fmt.Errorf("refusing to seed %s: it is not on this machine (use -i-know-this-is-not-production only if you are sure it is a throwaway environment)", u.Host)
	}
	if adminEmail == "" || adminPass == "" {
		return errors.New("the Platform Admin's -admin-email and -admin-password are required (or SEED_ADMIN_EMAIL / SEED_ADMIN_PASSWORD)")
	}
	names := strings.Split(places, ",")
	if len(names) != 2 {
		return errors.New("-places needs exactly two places")
	}
	s := &seeder{api: strings.TrimRight(api, "/"), hc: &http.Client{Timeout: 30 * time.Second}}
	if st, _ := s.call("GET", "/api/health", "", nil, nil); st != 200 {
		return fmt.Errorf("the API at %s is not answering (health check %d)", s.api, st)
	}
	s.password = randomPassword()

	var login session
	if err := s.must("POST", "/api/auth/login", "", map[string]string{"email": adminEmail, "password": adminPass}, &login); err != nil {
		return fmt.Errorf("Platform Admin sign-in: %w", err)
	}
	if login.EnrollmentRequired {
		return errors.New("the Platform Admin has not set up two-step sign-in yet: sign in once in the web app, add the secret to an authenticator app, and pass it as -admin-totp-secret (or SEED_ADMIN_TOTP_SECRET)")
	}
	if login.MFARequired {
		if adminTOTP == "" {
			return errors.New("the Platform Admin uses two-step sign-in: pass the authenticator secret as -admin-totp-secret (or SEED_ADMIN_TOTP_SECRET)")
		}
		var done session
		if err := s.verify(login.ChallengeToken, adminTOTP, &done); err != nil {
			return fmt.Errorf("Platform Admin two-step sign-in: %w", err)
		}
		login = done
	}
	super := login.Token

	var munis [2]place
	for i, n := range names {
		p, err := s.place(strings.TrimSpace(n))
		if err != nil {
			return err
		}
		munis[i] = p
	}
	var existing []struct {
		MunicipalityCode string `json:"municipalityCode"`
	}
	if err := s.must("GET", "/api/platform/tenants", super, nil, &existing); err != nil {
		if strings.Contains(err.Error(), "privacy_consent_required") {
			return errors.New("the Platform Admin has not accepted the privacy notice yet: sign in to the web app once and accept it, then run the seed again")
		}
		if strings.Contains(err.Error(), "password_change_required") {
			return errors.New("the Platform Admin has not chosen a new password yet: sign in to the web app once, set it, and pass that password as -admin-password")
		}
		return err
	}
	for _, t := range existing {
		if t.MunicipalityCode == munis[0].code || t.MunicipalityCode == munis[1].code {
			fmt.Println("Already seeded (a municipality of -places already has a tenant): nothing to do.")
			return nil
		}
	}

	fmt.Println("Seeding", s.api, "...")
	crops, err := s.crops(super)
	if err != nil {
		return err
	}
	a, err := s.municipality(super, munis[0], 0, crops, true)
	if err != nil {
		return err
	}
	b, err := s.municipality(super, munis[1], 1, crops, false)
	if err != nil {
		return err
	}
	if err := s.community(super, a, b); err != nil {
		return err
	}
	s.print(adminEmail)
	return nil
}

type place struct{ name, code, barangay, barangayName string }

type account struct{ id, email, token string }

type muni struct {
	tenantID string
	place    place
	admin    account
	staff    map[string]account // by preset
	farmers  []account
	buyers   []account
	supplier account
}

// ---- HTTP -------------------------------------------------------------------------------------------------------------

func (s *seeder) call(method, path, token string, body, out any) (int, error) {
	for attempt := 0; ; attempt++ {
		var rd io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rd = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, s.api+path, rd)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := s.hc.Do(req)
		if err != nil {
			return 0, err
		}
		data, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if res.StatusCode == http.StatusTooManyRequests && attempt < 3 { // a rate limit: wait it out
			fmt.Println("  (rate limited, waiting a minute)")
			time.Sleep(62 * time.Second)
			continue
		}
		if out != nil && res.StatusCode < 300 {
			_ = json.Unmarshal(data, out)
		}
		if res.StatusCode >= 300 {
			return res.StatusCode, fmt.Errorf("%s %s: %d %s", method, path, res.StatusCode, strings.TrimSpace(string(data)))
		}
		return res.StatusCode, nil
	}
}

func (s *seeder) must(method, path, token string, body, out any) error {
	_, err := s.call(method, path, token, body, out)
	return err
}

func randomPassword() string {
	const alphabet = "abcdefghjkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, 14)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(b) + "-1a"
}

func (s *seeder) place(name string) (place, error) {
	var kids []struct{ Name, Code string }
	if err := s.must("GET", "/api/locations?parent="+bukidnon, "", nil, &kids); err != nil {
		return place{}, err
	}
	for _, k := range kids {
		if k.Name == name {
			var brgys []struct{ Name, Code string }
			if err := s.must("GET", "/api/locations?parent="+k.Code, "", nil, &brgys); err != nil || len(brgys) == 0 {
				return place{}, fmt.Errorf("no barangays found for %s", name)
			}
			return place{name: name, code: k.Code, barangay: brgys[0].Code, barangayName: brgys[0].Name}, nil
		}
	}
	return place{}, fmt.Errorf("%q is not a city or municipality of Bukidnon in the official list", name)
}

// session is the answer of the sign-in routes: a session, or the next step.
type session struct {
	Token              string `json:"token"`
	User               struct{ ID, Email string }
	MFARequired        bool   `json:"mfaRequired"`
	ChallengeToken     string `json:"challengeToken"`
	EnrollmentRequired bool   `json:"enrollmentRequired"`
	EnrollmentToken    string `json:"enrollmentToken"`
}

// verify answers a two-step challenge with the code of the current 30-second step, or of the next one when the current one
// was already used (the server accepts a code once and remembers the newest step it saw). If both were used too (someone just signed
// in with a code of the next step), it waits for time to pass and tries again, up to three rounds.
func (s *seeder) verify(challenge, secret string, out *session) error {
	var err error
	for round := 0; round < 3; round++ {
		if round > 0 {
			time.Sleep(totpPeriod + time.Second)
		}
		for _, d := range []time.Duration{0, totpPeriod} {
			var code string
			if code, err = totp.GenerateCode(secret, time.Now().Add(d)); err != nil {
				return err
			}
			if err = s.must("POST", "/api/auth/mfa/verify", "", map[string]string{"challengeToken": challenge, "code": code}, out); err == nil {
				return nil
			}
		}
	}
	return err
}

const totpPeriod = 30 * time.Second

// enroll sets two-step sign-in up for an account that must have it (a Municipal/City Admin, staff who approve or invite) and
// returns its session and the authenticator secret, so the demo account can be used afterwards.
func (s *seeder) enroll(enrollmentToken string) (session, string, error) {
	var setup struct {
		Secret string `json:"secret"`
	}
	if err := s.must("POST", "/api/auth/mfa/setup", enrollmentToken, nil, &setup); err != nil {
		return session{}, "", err
	}
	code, err := totp.GenerateCode(setup.Secret, time.Now())
	if err != nil {
		return session{}, "", err
	}
	var done struct {
		Session session `json:"session"`
	}
	if err := s.must("POST", "/api/auth/mfa/enable", enrollmentToken, map[string]string{"code": code}, &done); err != nil {
		return session{}, "", err
	}
	return done.Session, setup.Secret, nil
}

// accept turns an invitation link into a signed-in account.
func (s *seeder) accept(link, role, note string) (account, error) {
	u, err := url.Parse(link)
	if err != nil {
		return account{}, err
	}
	var res session
	if err := s.must("POST", "/api/auth/accept-invite", "", map[string]any{"token": u.Query().Get("token"), "password": s.password, "acceptPrivacy": true}, &res); err != nil {
		return account{}, err
	}
	if res.EnrollmentRequired {
		var secret string
		if res, secret, err = s.enroll(res.EnrollmentToken); err != nil {
			return account{}, fmt.Errorf("two-step set-up: %w", err)
		}
		if note != "" {
			note += "; "
		}
		note += "authenticator secret " + secret
	}
	s.accounts = append(s.accounts, [3]string{role, res.User.Email, note})
	return account{id: res.User.ID, email: res.User.Email, token: res.Token}, nil
}

func (s *seeder) staff(admin, first, last, preset, position string, tag string) (account, error) {
	var res struct {
		InviteLink string `json:"inviteLink"`
	}
	email := fmt.Sprintf("%s.%s@demo.test", strings.ToLower(first), tag)
	if err := s.must("POST", "/api/tenant/staff", admin, map[string]string{"email": email, "firstName": first, "lastName": last, "preset": preset, "position": position}, &res); err != nil {
		return account{}, err
	}
	return s.accept(res.InviteLink, "LGU staff", preset+" ("+position+")")
}

func (s *seeder) member(admin, first, last, role, barangayName, tag string) (account, error) {
	var res struct {
		InviteLink string `json:"inviteLink"`
	}
	email := fmt.Sprintf("%s.%s@demo.test", strings.ToLower(first), tag)
	if err := s.must("POST", "/api/tenant/invites", admin, map[string]string{"email": email, "firstName": first, "lastName": last, "role": role, "barangay": barangayName}, &res); err != nil {
		return account{}, err
	}
	return s.accept(res.InviteLink, role, "")
}

// ---- the world --------------------------------------------------------------------------------------------------------

type cropDef struct {
	name, category, unit string
	local                []string
	price                float64 // a typical price per unit
}

var cropDefs = []cropDef{
	{"Rice (Palay)", "grains_cereals", "kg", []string{"Palay"}, 22}, {"White Corn", "grains_cereals", "kg", []string{"Mais"}, 18}, {"Yellow Corn", "grains_cereals", "kg", nil, 16},
	{"Tomato", "vegetables", "kg", []string{"Kamatis"}, 45}, {"Eggplant", "vegetables", "kg", []string{"Talong"}, 40}, {"Cabbage", "vegetables", "kg", []string{"Repolyo"}, 38},
	{"String Beans", "vegetables", "kg", []string{"Sitaw"}, 55}, {"Squash", "vegetables", "kg", []string{"Kalabasa"}, 25}, {"Okra", "vegetables", "kg", nil, 42},
	{"Banana (Lakatan)", "fruits", "kg", []string{"Saging"}, 35}, {"Pineapple", "fruits", "piece", []string{"Pinya"}, 30}, {"Mango", "fruits", "kg", []string{"Mangga"}, 70},
	{"Cassava", "root_crops", "kg", []string{"Kamoteng kahoy"}, 15}, {"Sweet Potato", "root_crops", "kg", []string{"Kamote"}, 28}, {"Ginger", "spices", "kg", []string{"Luya"}, 90},
	{"Chicken (Live)", "livestock_poultry", "kg", []string{"Manok"}, 120}, {"Hog (Live)", "livestock_poultry", "kg", []string{"Baboy"}, 190}, {"Tilapia", "fish", "kg", nil, 110},
	{"Coffee Beans", "other", "kg", []string{"Kape"}, 210}, {"Cacao Beans", "other", "kg", nil, 180},
}

// cropRef is a catalog crop: its id and the unit prices are recorded in.
type cropRef struct{ id, unit string }

// crops makes sure the demo crops are in the catalog. The API seeds some common crops itself at startup, so a crop that is
// already there (by its name or a local name) is used as it is.
func (s *seeder) crops(super string) (map[string]cropRef, error) {
	var existing []struct {
		ID, Name, DefaultUnit string
		LocalNames            []string
	}
	if err := s.must("GET", "/api/crops", "", nil, &existing); err != nil {
		return nil, err
	}
	lookup := map[string]cropRef{}
	for _, c := range existing {
		ref := cropRef{c.ID, c.DefaultUnit}
		lookup[strings.ToLower(c.Name)] = ref
		for _, l := range c.LocalNames {
			lookup[strings.ToLower(l)] = ref
		}
	}
	refs := map[string]cropRef{}
	created := 0
	for _, c := range cropDefs {
		if ref, ok := lookup[strings.ToLower(c.name)]; ok {
			refs[c.name] = ref
			continue
		}
		hit := false
		for _, l := range c.local {
			if ref, ok := lookup[strings.ToLower(l)]; ok {
				refs[c.name], hit = ref, true
			}
		}
		if hit {
			continue
		}
		units := []string{c.unit}
		if c.unit == "kg" {
			units = []string{"kg", "sack"}
		}
		local := c.local
		if local == nil {
			local = []string{}
		}
		var res struct{ ID string }
		if err := s.must("POST", "/api/platform/crops", super, map[string]any{"name": c.name, "category": c.category, "defaultUnit": c.unit, "units": units, "localNames": local}, &res); err != nil {
			return nil, fmt.Errorf("crop %s: %w", c.name, err)
		}
		refs[c.name] = cropRef{res.ID, c.unit}
		created++
	}
	fmt.Printf("  %d crops used (%d added to the catalog)\n", len(refs), created)
	return refs, nil
}

var firstNames = []string{"Maria", "Jose", "Ana", "Pedro", "Rosa", "Juan", "Elena", "Carlos", "Luz", "Ramon", "Nena", "Dante", "Gina", "Mario", "Lita", "Berto"}
var lastNames = []string{"Santos", "Reyes", "Cruz", "Bautista", "Garcia", "Mendoza", "Torres", "Villanueva", "Ramos", "Aquino", "Castillo", "Navarro"}

func name(i int) (string, string) {
	return firstNames[i%len(firstNames)], lastNames[(i*5+3)%len(lastNames)]
}

func (s *seeder) municipality(super string, p place, n int, crops map[string]cropRef, paid bool) (*muni, error) {
	m := &muni{place: p, staff: map[string]account{}}
	tag := fmt.Sprintf("m%d", n+1)
	adminEmail := "admin." + tag + "@demo.test"
	status := "trial"
	if paid {
		status = "active"
	}
	var created struct {
		Tenant struct{ ID string }
		Admin  struct{ InviteLink string }
	}
	if err := s.must("POST", "/api/platform/tenants", super, map[string]any{
		"name": p.name + " LGU (demo)", "type": "city", "locationCode": p.code, "seatLimit": 10, "status": status,
		"admin": map[string]string{"email": adminEmail, "firstName": "Admin", "lastName": strings.ToUpper(tag)},
	}, &created); err != nil {
		return nil, fmt.Errorf("tenant %s: %w", p.name, err)
	}
	m.tenantID = created.Tenant.ID
	var err error
	if m.admin, err = s.accept(created.Admin.InviteLink, "Municipal/City Admin", p.name); err != nil {
		return nil, err
	}
	if paid {
		if err := s.must("PUT", "/api/platform/tenants/"+m.tenantID+"/subscription", super, map[string]any{"planCode": "standard"}, nil); err != nil {
			fmt.Println("  (plan not assigned:", err, ")")
		}
	}
	fmt.Printf("  %s: tenant (%s)\n", p.name, status)

	presets := []struct{ preset, first, position string }{
		{"approver", "Aldo", "Records Officer"}, {"program_officer", "Perla", "Agricultural Technician"}, {"price_encoder", "Elmo", "Market Monitor"},
		{"guide_editor", "Gigi", "Agricultural Extension Worker"}, {"viewer", "Vince", "Auditor"},
	}
	if !paid {
		presets = presets[:3]
	}
	for _, st := range presets {
		if m.staff[st.preset], err = s.staff(m.admin.token, st.first, "Demo", st.preset, st.position, tag); err != nil {
			return nil, err
		}
	}

	people := []struct {
		role  string
		count int
	}{{"farmer", 6}, {"buyer", 2}, {"supplier", 1}}
	if !paid {
		people = []struct {
			role  string
			count int
		}{{"farmer", 3}, {"buyer", 1}, {"supplier", 1}}
	}
	i := n * 20
	for _, grp := range people {
		for k := 0; k < grp.count; k++ {
			first, last := name(i)
			acc, err := s.member(m.admin.token, first, last, grp.role, m.place.barangayName, fmt.Sprintf("%s%d", tag, i))
			if err != nil {
				return nil, err
			}
			switch grp.role {
			case "farmer":
				m.farmers = append(m.farmers, acc)
			case "buyer":
				m.buyers = append(m.buyers, acc)
			default:
				m.supplier = acc
			}
			i++
		}
	}
	// two people who registered themselves and wait for approval
	for k := 0; k < 2; k++ {
		first, last := name(i + 7)
		email := fmt.Sprintf("%s.pending%s%d@demo.test", strings.ToLower(first), tag, k)
		if err := s.must("POST", "/api/auth/register", "", map[string]any{"email": email, "password": s.password, "role": "farmer", "firstName": first, "lastName": last, "locationCode": p.barangay, "acceptPrivacy": true}, nil); err != nil {
			return nil, err
		}
		s.accounts = append(s.accounts, [3]string{"farmer (pending approval)", email, ""})
		i++
	}
	fmt.Printf("  %s: %d staff, %d farmers, %d buyers, a supplier, 2 pending\n", p.name, len(m.staff), len(m.farmers), len(m.buyers))

	if err := s.prices(m, crops); err != nil {
		return nil, err
	}
	if err := s.programs(m); err != nil {
		return nil, err
	}
	if err := s.marketplace(m); err != nil {
		return nil, err
	}
	return m, nil
}

func (s *seeder) prices(m *muni, crops map[string]cropRef) error {
	enc := m.staff["price_encoder"].token
	n := 0
	for ci, c := range cropDefs[:10] {
		for day := 29; day >= 0; day -= 2 {
			wobble := 1 + 0.06*float64((day*7+ci*3)%9-4)/4 // within about 6 percent of the usual price
			body := map[string]any{
				"cropId": crops[c.name].id, "unit": crops[c.name].unit, "price": float64(int(c.price*wobble*100)) / 100, "marketLocation": m.place.name + " Public Market",
				"recordedAt": time.Now().AddDate(0, 0, -day).Format("2006-01-02"), "source": "Demo survey",
			}
			if err := s.must("POST", "/api/market-prices", enc, body, nil); err != nil {
				return fmt.Errorf("price of %s: %w", c.name, err)
			}
			n++
		}
	}
	// one unusual price the recorder confirmed, so the outlier flag has something to show
	if err := s.must("POST", "/api/market-prices", enc, map[string]any{
		"cropId": crops["Tomato"].id, "unit": crops["Tomato"].unit, "price": 160, "marketLocation": m.place.name + " Public Market", "source": "Demo survey (typo checked)", "confirmOutlier": true,
	}, nil); err != nil {
		return err
	}
	fmt.Printf("  %s: %d price records\n", m.place.name, n+1)
	return nil
}

func (s *seeder) programs(m *muni) error {
	officer := m.staff["program_officer"].token
	deadline := time.Now().AddDate(0, 2, 0).Format("2006-01-02")
	var app struct{ ID string }
	if err := s.must("POST", "/api/programs", officer, map[string]any{
		"title": "Certified Rice Seed Subsidy", "description": "Free certified rice seed for smallholder rice farmers for the coming planting season.", "agency": "Municipal Agriculture Office",
		"eligibilityCriteria": []string{"Registered in RSBSA", "2 hectares or less"}, "requiredDocuments": []string{"RSBSA stub"}, "deadline": deadline,
	}, &app); err != nil {
		return err
	}
	var list struct{ ID string }
	if err := s.must("POST", "/api/programs", officer, map[string]any{
		"title": "Organic Fertilizer Beneficiaries 2026", "description": "Farmers chosen to receive organic fertilizer. The full list is attached.", "agency": "Municipal Agriculture Office",
		"type": "beneficiary_list", "eligibilityCriteria": []string{}, "requiredDocuments": []string{},
	}, &list); err != nil {
		return err
	}
	if err := s.uploadList(officer, list.ID); err != nil {
		return err
	}
	for i, f := range m.farmers {
		if i >= 3 {
			break
		}
		if err := s.must("POST", "/api/programs/"+app.ID+"/applications", f.token, map[string]any{
			"rsbsaNumber": fmt.Sprintf("DEMO-%04d", 1000+i), "farmSizeHectares": 1.5 + float64(i)/2, "cropsGrown": []string{"rice"}, "submittedDocs": []string{"RSBSA stub"},
		}, nil); err != nil {
			return fmt.Errorf("application: %w", err)
		}
	}
	var apps []struct{ ID string }
	if err := s.must("GET", "/api/programs/"+app.ID+"/applications", officer, nil, &apps); err == nil {
		for i, a := range apps {
			st := []string{"approved", "rejected", "under_review"}[i%3]
			_ = s.must("PUT", "/api/programs/applications/"+a.ID+"/status", officer, map[string]any{"status": st, "remarks": "Demo decision"}, nil)
		}
	}
	fmt.Printf("  %s: 2 programs, %d applications\n", m.place.name, min(3, len(m.farmers)))
	return nil
}

func (s *seeder) uploadList(token, programID string) error {
	pdf := "%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj\n2 0 obj<</Type/Pages/Count 0/Kids[]>>endobj\ntrailer<</Root 1 0 R>>\n%%EOF\n% Demo beneficiary list (fake names)\n"
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fw, _ := w.CreateFormFile("file", "beneficiaries-demo.pdf")
	_, _ = fw.Write([]byte(pdf))
	_ = w.Close()
	req, _ := http.NewRequest("PUT", s.api+"/api/programs/"+programID+"/list", &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := s.hc.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		data, _ := io.ReadAll(res.Body)
		return fmt.Errorf("beneficiary list upload: %d %s", res.StatusCode, strings.TrimSpace(string(data)))
	}
	return nil
}

func (s *seeder) marketplace(m *muni) error {
	crops := []struct {
		name, category, unit string
		qty, price           float64
	}{{"Tomato", "Vegetables", "kg", 120, 42}, {"Eggplant", "Vegetables", "kg", 80, 38}, {"Cabbage", "Vegetables", "kg", 200, 35}, {"Banana (Lakatan)", "Fruits", "kg", 300, 32}, {"Cassava", "Root Crops", "kg", 500, 14}, {"Ginger", "Spices", "kg", 60, 88}}
	for i, c := range crops {
		f := m.farmers[i%len(m.farmers)]
		if err := s.must("POST", "/api/produce/listings", f.token, map[string]any{
			"cropName": c.name, "category": c.category, "quantity": c.qty, "unit": c.unit, "pricePerUnit": c.price,
			"harvestDate": time.Now().AddDate(0, 0, -2).Format("2006-01-02"), "location": m.place.name, "description": "Fresh from the field (demo).",
		}, nil); err != nil {
			return fmt.Errorf("listing %s: %w", c.name, err)
		}
	}
	products := []struct {
		name, category, unit string
		price                float64
		stock                int
	}{{"Organic Compost 25kg", "fertilizer", "sack", 650, 80}, {"Hybrid Corn Seed 5kg", "seeds_seedlings", "bag", 1450, 40}, {"Knapsack Sprayer 16L", "machinery_equipment", "piece", 1800, 15}}
	for _, p := range products {
		if err := s.must("POST", "/api/supply/products", m.supplier.token, map[string]any{
			"name": p.name, "category": p.category, "description": "Demo product", "price": p.price, "stockQuantity": p.stock, "unit": p.unit, "location": m.place.name,
		}, nil); err != nil {
			return fmt.Errorf("product %s: %w", p.name, err)
		}
	}
	fmt.Printf("  %s: %d produce listings, %d supply products\n", m.place.name, len(crops), len(products))
	return nil
}

func (s *seeder) community(super string, a, b *muni) error {
	posts := []struct{ title, body, cat string }{
		{"Early scouting saved my corn", "Checked the whorls at dawn and removed egg clusters by hand. No spraying needed this week.", "pest_control"},
		{"Tomato prices this week", "Public market is paying around 45 per kilo. Anyone selling in bulk?", "market_talk"},
		{"Drip lines for the dry season", "Switched two rows to drip and the water bill dropped. Happy to share the layout.", "crop_advice"},
		{"Looking for a second-hand hand tractor", "Anyone selling a small hand tractor in good condition?", "equipment"},
	}
	var ids []string
	for i, p := range posts {
		f := a.farmers[i%len(a.farmers)]
		var res struct{ ID string }
		if err := s.must("POST", "/api/community/posts", f.token, map[string]any{"title": p.title, "body": p.body, "category": p.cat}, &res); err != nil {
			return fmt.Errorf("post: %w", err)
		}
		ids = append(ids, res.ID)
	}
	g := b.farmers[0]
	for i, id := range ids {
		_ = s.must("POST", "/api/community/posts/"+id+"/react", g.token, map[string]any{"reaction": []string{"like", "support", "insight", "love"}[i%4]}, nil)
		if i%2 == 0 {
			_ = s.must("POST", "/api/community/posts/"+id+"/comments", g.token, map[string]any{"body": "Thanks for sharing, this helps."}, nil)
		}
	}
	// follows, one block and one report, so those screens have something to show
	_ = s.must("POST", "/api/community/profiles/"+a.farmers[0].id+"/follow", g.token, nil, nil)
	_ = s.must("POST", "/api/community/profiles/"+a.farmers[1].id+"/follow", g.token, nil, nil)
	if len(a.buyers) > 0 {
		_ = s.must("POST", "/api/community/blocks/"+a.buyers[0].id, a.farmers[2].token, nil, nil)
		_ = s.must("POST", "/api/community/reports", a.buyers[0].token, map[string]any{"targetId": a.farmers[3].id, "reason": "spam", "note": "Demo report: posts the same offer repeatedly."}, nil)
	}
	// guides: one published and one draft from each municipality's guide editor; the starter guides are seeded by the API itself
	if ed, ok := a.staff["guide_editor"]; ok {
		step := []map[string]string{{"title": "Prepare the bed", "details": "Loosen the soil and add compost."}, {"title": "Plant and water", "details": "Plant at the right spacing and water the same day."}}
		for i, publish := range []bool{true, false} {
			title := []string{"Starting a vegetable bed", "Composting basics (draft)"}[i]
			if err := s.must("POST", "/api/guides", ed.token, map[string]any{
				"title": title, "summary": "A short, practical guide written by the municipal office.", "topic": "crop", "language": "english",
				"overview": "Simple steps that work for smallholders.", "materials": []string{"Compost", "Hand tools"}, "steps": step, "publish": publish,
			}, nil); err != nil {
				return fmt.Errorf("guide: %w", err)
			}
		}
	}
	fmt.Println("  community: posts, reactions, comments, follows, a block, a report, guides")
	return nil
}

func (s *seeder) print(adminEmail string) {
	fmt.Println("\nDone. Sign in with these demo accounts (the password is the same for all of them and is shown only now):")
	fmt.Printf("\n  password: %s\n\n", s.password)
	fmt.Printf("  %-26s %-40s %s\n", "ROLE", "EMAIL", "NOTE")
	fmt.Printf("  %-26s %-40s %s\n", "Platform Admin", adminEmail, "(your own password)")
	for _, a := range s.accounts {
		fmt.Printf("  %-26s %-40s %s\n", a[0], a[1], a[2])
	}
	fmt.Println()
}
