package handlers_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"family-planning/internal/auth"
	"family-planning/internal/database"
	"family-planning/internal/handlers"
	"family-planning/internal/models"
)

type env struct {
	t     *testing.T
	store *models.Store
	srv   *httptest.Server
}

func newEnv(t *testing.T) *env {
	t.Helper()
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	store := models.NewStore(db)
	mgr := &auth.Manager{Store: store, Secret: "test"}
	static := fstest.MapFS{
		"index.html":    {Data: []byte("<html>SPA</html>")},
		"assets/app.js": {Data: []byte("console.log(1)")},
	}
	srv := httptest.NewServer(handlers.NewServer(store, mgr, static))
	t.Cleanup(srv.Close)
	return &env{t: t, store: store, srv: srv}
}

// client garde le cookie de session.
type client struct {
	e      *env
	cookie *http.Cookie
}

func (e *env) anon() *client { return &client{e: e} }

func (c *client) do(method, path string, body any) (int, []byte) {
	c.e.t.Helper()
	var rd *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	req, _ := http.NewRequest(method, c.e.srv.URL+path, rd)
	if c.cookie != nil {
		req.AddCookie(c.cookie)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.e.t.Fatal(err)
	}
	defer resp.Body.Close()
	for _, ck := range resp.Cookies() {
		if ck.Name == auth.CookieName && ck.MaxAge >= 0 {
			c.cookie = ck
		}
	}
	var buf bytes.Buffer
	buf.ReadFrom(resp.Body)
	return resp.StatusCode, buf.Bytes()
}

func (c *client) expect(want int, method, path string, body any) []byte {
	c.e.t.Helper()
	got, b := c.do(method, path, body)
	if got != want {
		c.e.t.Fatalf("%s %s: attendu %d, reçu %d (%s)", method, path, want, got, b)
	}
	return b
}

// user crée un compte actif directement en base puis se connecte.
func (e *env) user(email, role string) (*client, int64) {
	e.t.Helper()
	h, _ := auth.HashPassword("password123")
	u, err := e.store.CreateUser(email, email, "", h, role, "active")
	if err != nil {
		e.t.Fatal(err)
	}
	c := e.anon()
	c.expect(200, "POST", "/api/auth/login", map[string]string{"email": email, "password": "password123"})
	return c, u.ID
}

type seeded struct{ event, post, shiftA, shiftB, shiftOverlap int64 }

func (e *env) seed(admin *client, published bool) seeded {
	e.t.Helper()
	var ev models.Event
	json.Unmarshal(admin.expect(201, "POST", "/api/events", map[string]any{
		"title": "Soirée test", "date_start": "2026-06-01T18:00:00Z", "date_end": "2026-06-02T04:00:00Z",
		"location": "Hangar", "is_published": published}), &ev)
	var p models.Post
	json.Unmarshal(admin.expect(201, "POST", fmt.Sprintf("/api/events/%d/posts", ev.ID), map[string]any{"name": "Bar"}), &p)
	mk := func(s, en string, max int) int64 {
		var sh models.Shift
		json.Unmarshal(admin.expect(201, "POST", fmt.Sprintf("/api/posts/%d/shifts", p.ID),
			map[string]any{"start_time": s, "end_time": en, "max_volunteers": max}), &sh)
		return sh.ID
	}
	return seeded{
		event:        ev.ID,
		post:         p.ID,
		shiftA:       mk("2026-06-01T18:00:00Z", "2026-06-01T20:00:00Z", 1),
		shiftB:       mk("2026-06-01T20:00:00Z", "2026-06-01T22:00:00Z", 2),
		shiftOverlap: mk("2026-06-01T19:00:00Z", "2026-06-01T21:00:00Z", 2),
	}
}

func TestBootstrapAdmin(t *testing.T) {
	e := newEnv(t)
	if err := auth.Bootstrap(e.store, "root@x.fr", "supersecret", "root"); err != nil {
		t.Fatal(err)
	}
	// Idempotent : un second appel ne crée rien.
	if err := auth.Bootstrap(e.store, "other@x.fr", "supersecret", "other"); err != nil {
		t.Fatal(err)
	}
	users, _ := e.store.ListUsers("")
	if len(users) != 1 || users[0].Role != "admin" || users[0].Status != "active" {
		t.Fatalf("bootstrap inattendu: %+v", users)
	}
	c := e.anon()
	c.expect(200, "POST", "/api/auth/login", map[string]string{"email": "root@x.fr", "password": "supersecret"})
}

func TestRegistrationWorkflow(t *testing.T) {
	e := newEnv(t)
	admin, _ := e.user("admin@x.fr", "admin")
	c := e.anon()

	c.expect(400, "POST", "/api/auth/register", map[string]string{"pseudo": "a", "email": "bad", "password": "password123"})
	c.expect(400, "POST", "/api/auth/register", map[string]string{"pseudo": "a", "email": "a@x.fr", "password": "short"})
	c.expect(201, "POST", "/api/auth/register", map[string]string{"pseudo": "Neo", "email": "neo@x.fr", "password": "password123"})
	c.expect(409, "POST", "/api/auth/register", map[string]string{"pseudo": "Neo2", "email": "NEO@x.fr", "password": "password123"})

	// Compte pending : pas de connexion, pas d'accès.
	c.expect(403, "POST", "/api/auth/login", map[string]string{"email": "neo@x.fr", "password": "password123"})
	c.expect(401, "GET", "/api/events", nil)

	var pending []models.User
	json.Unmarshal(admin.expect(200, "GET", "/api/admin/users?status=pending", nil), &pending)
	if len(pending) != 1 {
		t.Fatalf("1 demande attendue, reçu %d", len(pending))
	}
	id := pending[0].ID
	admin.expect(400, "POST", fmt.Sprintf("/api/admin/users/%d/approve", id), map[string]string{"role": "root"})
	admin.expect(200, "POST", fmt.Sprintf("/api/admin/users/%d/approve", id), map[string]string{"role": "volunteer"})
	admin.expect(404, "POST", fmt.Sprintf("/api/admin/users/%d/approve", id), map[string]string{"role": "volunteer"})

	c.expect(200, "POST", "/api/auth/login", map[string]string{"email": "neo@x.fr", "password": "password123"})
	c.expect(200, "GET", "/api/events", nil)
	c.expect(401, "POST", "/api/auth/login", map[string]string{"email": "neo@x.fr", "password": "wrong-password"})

	// Refus d'une demande.
	c.expect(201, "POST", "/api/auth/register", map[string]string{"pseudo": "Bad", "email": "bad@x.fr", "password": "password123"})
	u, _ := e.store.UserByEmail("bad@x.fr")
	admin.expect(204, "POST", fmt.Sprintf("/api/admin/users/%d/reject", u.ID), nil)
	if _, err := e.store.UserByEmail("bad@x.fr"); err == nil {
		t.Fatal("la demande refusée devrait être supprimée")
	}
	// Refuser un compte actif est interdit.
	admin.expect(409, "POST", fmt.Sprintf("/api/admin/users/%d/reject", id), nil)
}

func TestLogoutInvalidatesSession(t *testing.T) {
	e := newEnv(t)
	c, _ := e.user("v@x.fr", "volunteer")
	c.expect(200, "GET", "/api/auth/me", nil)
	old := c.cookie
	c.expect(204, "POST", "/api/auth/logout", nil)
	c.cookie = old
	c.expect(401, "GET", "/api/auth/me", nil)
}

func TestSessionCookieIsHttpOnly(t *testing.T) {
	e := newEnv(t)
	h, _ := auth.HashPassword("password123")
	e.store.CreateUser("a", "a@x.fr", "", h, "admin", "active")
	b, _ := json.Marshal(map[string]string{"email": "a@x.fr", "password": "password123"})
	resp, err := http.Post(e.srv.URL+"/api/auth/login", "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	for _, ck := range resp.Cookies() {
		if ck.Name == auth.CookieName {
			if !ck.HttpOnly {
				t.Fatal("cookie non HttpOnly")
			}
			return
		}
	}
	t.Fatal("cookie de session absent")
}

func TestRolePermissions(t *testing.T) {
	e := newEnv(t)
	admin, _ := e.user("admin@x.fr", "admin")
	vol, _ := e.user("vol@x.fr", "volunteer")
	view, _ := e.user("view@x.fr", "viewer")
	s := e.seed(admin, true)

	ev := map[string]any{"title": "x", "date_start": "2026-06-01T18:00:00Z", "date_end": "2026-06-02T04:00:00Z"}
	for name, c := range map[string]*client{"volunteer": vol, "viewer": view, "anon": e.anon()} {
		want := 403
		if name == "anon" {
			want = 401
		}
		c.expect(want, "POST", "/api/events", ev)
		c.expect(want, "DELETE", fmt.Sprintf("/api/events/%d", s.event), nil)
		c.expect(want, "GET", "/api/admin/users", nil)
		c.expect(want, "POST", fmt.Sprintf("/api/events/%d/posts", s.event), map[string]any{"name": "x"})
	}

	// Lecture autorisée pour tout compte actif.
	for _, c := range []*client{admin, vol, view} {
		c.expect(200, "GET", fmt.Sprintf("/api/events/%d", s.event), nil)
	}

	// Un viewer ne peut pas s'inscrire ni se désinscrire.
	view.expect(403, "POST", fmt.Sprintf("/api/shifts/%d/signup", s.shiftB), nil)
	view.expect(403, "DELETE", fmt.Sprintf("/api/shifts/%d/signup", s.shiftB), nil)
	// Un volunteer ne peut pas affecter quelqu'un d'autre.
	vol.expect(403, "POST", fmt.Sprintf("/api/shifts/%d/assignments", s.shiftB), map[string]any{"user_id": 1})
}

func TestUnpublishedEventHiddenFromNonAdmin(t *testing.T) {
	e := newEnv(t)
	admin, _ := e.user("admin@x.fr", "admin")
	vol, _ := e.user("vol@x.fr", "volunteer")
	s := e.seed(admin, false)

	var list []models.Event
	json.Unmarshal(vol.expect(200, "GET", "/api/events", nil), &list)
	if len(list) != 0 {
		t.Fatalf("le bénévole ne doit pas voir de soirée non publiée: %d", len(list))
	}
	vol.expect(404, "GET", fmt.Sprintf("/api/events/%d", s.event), nil)
	vol.expect(404, "POST", fmt.Sprintf("/api/shifts/%d/signup", s.shiftA), nil)
	json.Unmarshal(admin.expect(200, "GET", "/api/events", nil), &list)
	if len(list) != 1 {
		t.Fatal("l'admin doit voir la soirée non publiée")
	}
}

func TestSignupCapacityOverlapAndUnsignup(t *testing.T) {
	e := newEnv(t)
	admin, _ := e.user("admin@x.fr", "admin")
	v1, _ := e.user("v1@x.fr", "volunteer")
	v2, _ := e.user("v2@x.fr", "volunteer")
	s := e.seed(admin, true)
	su := func(id int64) string { return fmt.Sprintf("/api/shifts/%d/signup", id) }

	v1.expect(201, "POST", su(s.shiftA), nil)
	v1.expect(409, "POST", su(s.shiftA), nil) // doublon
	v2.expect(409, "POST", su(s.shiftA), nil) // capacité 1 atteinte

	v1.expect(409, "POST", su(s.shiftOverlap), nil) // chevauche A (19-21 vs 18-20)
	v1.expect(201, "POST", su(s.shiftB), nil)       // adjacent (20-22) : OK

	var mine []models.MyAssignment
	json.Unmarshal(v1.expect(200, "GET", "/api/me/assignments", nil), &mine)
	if len(mine) != 2 || mine[0].ShiftID != s.shiftA || mine[0].PostName != "Bar" {
		t.Fatalf("planning perso inattendu: %+v", mine)
	}

	v1.expect(204, "DELETE", su(s.shiftA), nil)
	v1.expect(404, "DELETE", su(s.shiftA), nil)
	v2.expect(201, "POST", su(s.shiftA), nil) // la place est libérée

	var d models.EventDetail
	json.Unmarshal(v2.expect(200, "GET", fmt.Sprintf("/api/events/%d", s.event), nil), &d)
	if len(d.Posts) != 1 || len(d.Posts[0].Shifts) != 3 {
		t.Fatalf("détail inattendu: %+v", d)
	}
}

func TestAdminAssignUnassign(t *testing.T) {
	e := newEnv(t)
	admin, _ := e.user("admin@x.fr", "admin")
	_, volID := e.user("v@x.fr", "volunteer")
	_, viewID := e.user("w@x.fr", "viewer")
	s := e.seed(admin, true)

	path := fmt.Sprintf("/api/shifts/%d/assignments", s.shiftA)
	admin.expect(400, "POST", path, map[string]any{"user_id": viewID})
	admin.expect(404, "POST", path, map[string]any{"user_id": 9999})
	admin.expect(201, "POST", path, map[string]any{"user_id": volID})
	admin.expect(204, "DELETE", fmt.Sprintf("%s/%d", path, volID), nil)
	admin.expect(404, "DELETE", fmt.Sprintf("%s/%d", path, volID), nil)
}

func TestUpdateShift(t *testing.T) {
	e := newEnv(t)
	admin, _ := e.user("admin@x.fr", "admin")
	v1, _ := e.user("v1@x.fr", "volunteer")
	v2, _ := e.user("v2@x.fr", "volunteer")
	s := e.seed(admin, true)
	put := func(id int64, start, end string, max int) map[string]any {
		return map[string]any{"start_time": start, "end_time": end, "max_volunteers": max}
	}
	path := func(id int64) string { return fmt.Sprintf("/api/shifts/%d", id) }

	v1.expect(403, "PUT", path(s.shiftA), put(s.shiftA, "2026-06-01T18:00:00Z", "2026-06-01T19:00:00Z", 1))
	admin.expect(404, "PUT", path(9999), put(0, "2026-06-01T18:00:00Z", "2026-06-01T19:00:00Z", 1))
	admin.expect(400, "PUT", path(s.shiftA), put(s.shiftA, "2026-06-01T20:00:00Z", "2026-06-01T19:00:00Z", 1))

	// Changement d'horaire sans inscrit.
	admin.expect(200, "PUT", path(s.shiftA), put(s.shiftA, "2026-06-01T17:00:00Z", "2026-06-01T19:00:00Z", 1))

	// Inscrits : capacité et chevauchement protégés.
	v1.expect(201, "POST", fmt.Sprintf("/api/shifts/%d/signup", s.shiftA), nil) // 17-19
	v1.expect(201, "POST", fmt.Sprintf("/api/shifts/%d/signup", s.shiftB), nil) // 20-22
	v2.expect(201, "POST", fmt.Sprintf("/api/shifts/%d/signup", s.shiftB), nil)
	admin.expect(409, "PUT", path(s.shiftB), put(s.shiftB, "2026-06-01T20:00:00Z", "2026-06-01T22:00:00Z", 1)) // 2 inscrits > 1
	admin.expect(409, "PUT", path(s.shiftA), put(s.shiftA, "2026-06-01T17:00:00Z", "2026-06-01T21:00:00Z", 1)) // chevauche B pour v1
	admin.expect(200, "PUT", path(s.shiftA), put(s.shiftA, "2026-06-01T17:00:00Z", "2026-06-01T20:00:00Z", 1)) // adjacent OK
}

func TestShiftValidation(t *testing.T) {
	e := newEnv(t)
	admin, _ := e.user("admin@x.fr", "admin")
	s := e.seed(admin, true)
	p := fmt.Sprintf("/api/posts/%d/shifts", s.post)
	admin.expect(400, "POST", p, map[string]any{"start_time": "2026-06-01T20:00:00Z", "end_time": "2026-06-01T19:00:00Z", "max_volunteers": 1})
	admin.expect(400, "POST", p, map[string]any{"start_time": "2026-06-01T18:00:00Z", "end_time": "2026-06-01T19:00:00Z", "max_volunteers": 0})
	admin.expect(400, "POST", p, map[string]any{"start_time": "nope", "end_time": "2026-06-01T19:00:00Z", "max_volunteers": 1})
	admin.expect(404, "POST", "/api/posts/9999/shifts", map[string]any{"start_time": "2026-06-01T18:00:00Z", "end_time": "2026-06-01T19:00:00Z", "max_volunteers": 1})
	// Fuseaux : 20:00+02:00 == 18:00Z, normalisé en UTC.
	var sh models.Shift
	json.Unmarshal(admin.expect(201, "POST", p, map[string]any{"start_time": "2026-06-01T20:00:00+02:00", "end_time": "2026-06-01T21:00:00+02:00", "max_volunteers": 1}), &sh)
	if sh.StartTime != "2026-06-01T18:00:00Z" {
		t.Fatalf("heure non normalisée: %s", sh.StartTime)
	}
}

func TestDeleteCascade(t *testing.T) {
	e := newEnv(t)
	admin, _ := e.user("admin@x.fr", "admin")
	vol, volID := e.user("v@x.fr", "volunteer")
	s := e.seed(admin, true)
	vol.expect(201, "POST", fmt.Sprintf("/api/shifts/%d/signup", s.shiftA), nil)

	count := func() (n int) {
		e.store.DB.QueryRow(`SELECT COUNT(*) FROM assignments`).Scan(&n)
		return
	}
	// Suppression d'un profil : inscriptions et sessions supprimées en cascade.
	admin.expect(204, "DELETE", fmt.Sprintf("/api/admin/users/%d", volID), nil)
	if count() != 0 {
		t.Fatal("les inscriptions devraient être supprimées en cascade")
	}
	vol.expect(401, "GET", "/api/auth/me", nil)

	// Suppression d'une soirée : postes, créneaux, inscriptions en cascade.
	v2, _ := e.user("v2@x.fr", "volunteer")
	v2.expect(201, "POST", fmt.Sprintf("/api/shifts/%d/signup", s.shiftA), nil)
	admin.expect(204, "DELETE", fmt.Sprintf("/api/events/%d", s.event), nil)
	var n int
	e.store.DB.QueryRow(`SELECT (SELECT COUNT(*) FROM posts)+(SELECT COUNT(*) FROM shifts)+(SELECT COUNT(*) FROM assignments)`).Scan(&n)
	if n != 0 {
		t.Fatalf("cascade incomplète: %d lignes restantes", n)
	}
	admin.expect(404, "DELETE", fmt.Sprintf("/api/events/%d", s.event), nil)
}

func TestLastAdminProtection(t *testing.T) {
	e := newEnv(t)
	admin, adminID := e.user("admin@x.fr", "admin")

	admin.expect(409, "DELETE", fmt.Sprintf("/api/admin/users/%d", adminID), nil)
	admin.expect(409, "PUT", fmt.Sprintf("/api/admin/users/%d/role", adminID), map[string]string{"role": "volunteer"})

	// Avec un second admin actif, c'est possible.
	_, id2 := e.user("admin2@x.fr", "admin")
	admin.expect(204, "PUT", fmt.Sprintf("/api/admin/users/%d/role", id2), map[string]string{"role": "volunteer"})
	admin.expect(409, "DELETE", fmt.Sprintf("/api/admin/users/%d", adminID), nil)
	admin.expect(400, "PUT", fmt.Sprintf("/api/admin/users/%d/role", id2), map[string]string{"role": "king"})
	admin.expect(404, "PUT", "/api/admin/users/9999/role", map[string]string{"role": "viewer"})
}

func TestPurgeUsers(t *testing.T) {
	e := newEnv(t)
	admin, _ := e.user("admin@x.fr", "admin")
	e.user("v1@x.fr", "volunteer")
	e.user("v2@x.fr", "volunteer")
	e.user("w@x.fr", "viewer")
	h, _ := auth.HashPassword("password123")
	e.store.CreateUser("p", "p@x.fr", "", h, "viewer", "pending")

	admin.expect(400, "POST", "/api/admin/users/purge", map[string]any{"roles": []string{"admin"}})
	var res map[string]int64
	json.Unmarshal(admin.expect(200, "POST", "/api/admin/users/purge", map[string]any{"roles": []string{"volunteer", "viewer"}}), &res)
	if res["deleted"] != 3 {
		t.Fatalf("3 suppressions attendues, reçu %d", res["deleted"])
	}
	users, _ := e.store.ListUsers("")
	if len(users) != 2 { // admin + demande pending préservée
		t.Fatalf("2 comptes attendus (admin + pending), reçu %d", len(users))
	}
}

func TestSPAFallback(t *testing.T) {
	e := newEnv(t)
	get := func(p string) (int, string) {
		resp, err := http.Get(e.srv.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var buf bytes.Buffer
		buf.ReadFrom(resp.Body)
		return resp.StatusCode, buf.String()
	}
	if code, body := get("/"); code != 200 || body != "<html>SPA</html>" {
		t.Fatalf("/ : %d %q", code, body)
	}
	if code, body := get("/planning/42"); code != 200 || body != "<html>SPA</html>" {
		t.Fatalf("route SPA : %d %q", code, body)
	}
	if code, body := get("/assets/app.js"); code != 200 || body != "console.log(1)" {
		t.Fatalf("asset : %d %q", code, body)
	}
	if code, _ := get("/api/inconnu"); code != 404 {
		t.Fatalf("route API inconnue doit être 404, reçu %d", code)
	}
}

func TestMigrationsAndPragmas(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var fk int
	db.QueryRow(`PRAGMA foreign_keys`).Scan(&fk)
	if fk != 1 {
		t.Fatal("foreign_keys doit être activé")
	}
	if err := database.Migrate(db); err != nil { // idempotent
		t.Fatal(err)
	}
}

func TestWALAndBackupOnFile(t *testing.T) {
	path := t.TempDir() + "/t.db"
	db, err := database.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var mode string
	db.QueryRow(`PRAGMA journal_mode`).Scan(&mode)
	if mode != "wal" {
		t.Fatalf("journal_mode=%s, wal attendu", mode)
	}
	if err := database.Backup(db, t.TempDir()+"/b.db"); err != nil {
		t.Fatal(err)
	}
}

func TestCalendarICSOnlyOwnShifts(t *testing.T) {
	e := newEnv(t)
	admin, _ := e.user("admin@x.fr", "admin")
	v1, _ := e.user("v1@x.fr", "volunteer")
	v2, _ := e.user("v2@x.fr", "volunteer")
	s := e.seed(admin, true)
	su := func(id int64) string { return fmt.Sprintf("/api/shifts/%d/signup", id) }
	one := func(id int64) string { return fmt.Sprintf("/api/me/shifts/%d/calendar.ics", id) }

	v1.expect(201, "POST", su(s.shiftA), nil)
	v2.expect(201, "POST", su(s.shiftB), nil)

	all := string(v1.expect(200, "GET", "/api/me/calendar.ics", nil))
	if strings.Count(all, "BEGIN:VEVENT") != 1 || !strings.Contains(all, "DTSTART:20260601T180000Z") ||
		!strings.Contains(all, "SUMMARY:Bar – Soirée test") || strings.Contains(all, "T200000Z\r\nDTEND:20260601T220000Z") {
		t.Fatalf("ics inattendu pour v1:\n%s", all)
	}
	v1.expect(200, "GET", one(s.shiftA), nil)
	v1.expect(404, "GET", one(s.shiftB), nil) // créneau d'un autre bénévole
	v2.expect(404, "GET", one(s.shiftA), nil)
	e.anon().expect(401, "GET", "/api/me/calendar.ics", nil)

	empty := string(admin.expect(200, "GET", "/api/me/calendar.ics", nil))
	if strings.Contains(empty, "BEGIN:VEVENT") {
		t.Fatalf("l'admin ne doit voir que ses propres créneaux:\n%s", empty)
	}
}

func TestEventPlanningPDF(t *testing.T) {
	e := newEnv(t)
	admin, _ := e.user("admin@x.fr", "admin")
	v1, _ := e.user("v1@x.fr", "volunteer")
	viewer, _ := e.user("viewer@x.fr", "viewer")
	pub := e.seed(admin, true)
	hidden := e.seed(admin, false)
	v1.expect(201, "POST", fmt.Sprintf("/api/shifts/%d/signup", pub.shiftA), nil)
	url := func(id int64) string { return fmt.Sprintf("/api/events/%d/planning.pdf?tz=Europe/Paris", id) }

	for name, c := range map[string]*client{"admin": admin, "volunteer": v1, "viewer": viewer} {
		b := c.expect(200, "GET", url(pub.event), nil)
		if !bytes.HasPrefix(b, []byte("%PDF-")) || !bytes.Contains(b[len(b)-16:], []byte("%%EOF")) {
			t.Fatalf("%s : PDF invalide", name)
		}
	}
	// fuseau inconnu -> repli sur le fuseau par défaut, pas d'erreur
	admin.expect(200, "GET", fmt.Sprintf("/api/events/%d/planning.pdf?tz=Nope/Zone", pub.event), nil)

	e.anon().expect(401, "GET", url(pub.event), nil)
	admin.expect(404, "GET", url(99999), nil)
	// soirée non publiée : admin seulement
	admin.expect(200, "GET", url(hidden.event), nil)
	v1.expect(404, "GET", url(hidden.event), nil)
}

func TestPreferencesPermissionsAndValidation(t *testing.T) {
	e := newEnv(t)
	admin, _ := e.user("admin@x.fr", "admin")
	vol, _ := e.user("v@x.fr", "volunteer")
	viewer, _ := e.user("w@x.fr", "viewer")
	pub := e.seed(admin, true)
	hidden := e.seed(admin, false)
	path := func(ev int64) string { return fmt.Sprintf("/api/events/%d/preferences", ev) }

	viewer.expect(403, "GET", path(pub.event), nil)
	e.anon().expect(401, "GET", path(pub.event), nil)
	vol.expect(404, "GET", path(hidden.event), nil) // soirée non publiée

	good := map[string]any{
		"post_ids":         []int64{pub.post},
		"unavailabilities": []map[string]string{{"start_time": "2026-06-01T22:00:00+02:00", "end_time": "2026-06-02T01:00:00+02:00"}},
	}
	vol.expect(400, "PUT", path(pub.event), map[string]any{"post_ids": []int64{hidden.post}}) // poste d'une autre soirée
	vol.expect(400, "PUT", path(pub.event), map[string]any{"unavailabilities": []map[string]string{
		{"start_time": "2026-06-01T20:00:00Z", "end_time": "2026-06-01T19:00:00Z"}}})
	vol.expect(400, "PUT", path(pub.event), map[string]any{"unavailabilities": []map[string]string{
		{"start_time": "pas une date", "end_time": "2026-06-01T19:00:00Z"}}})

	var got models.Preferences
	json.Unmarshal(vol.expect(200, "PUT", path(pub.event), good), &got)
	if len(got.PostIDs) != 1 || got.PostIDs[0] != pub.post || len(got.Unavailabilities) != 1 ||
		got.Unavailabilities[0].StartTime != "2026-06-01T20:00:00Z" {
		t.Fatalf("préférences inattendues : %+v", got)
	}
	// un PUT remplace tout
	json.Unmarshal(vol.expect(200, "PUT", path(pub.event), map[string]any{}), &got)
	if len(got.PostIDs) != 0 || len(got.Unavailabilities) != 0 {
		t.Fatalf("les préférences auraient dû être vidées : %+v", got)
	}

	vol.expect(403, "POST", fmt.Sprintf("/api/events/%d/generate", pub.event), nil)
	viewer.expect(403, "POST", fmt.Sprintf("/api/events/%d/generate", pub.event), nil)
}

func TestGeneratePlanning(t *testing.T) {
	e := newEnv(t)
	admin, _ := e.user("admin@x.fr", "admin")
	v1, id1 := e.user("v1@x.fr", "volunteer")
	v2, _ := e.user("v2@x.fr", "volunteer")
	v3, _ := e.user("v3@x.fr", "volunteer")
	s := e.seed(admin, true) // A 18-20 (1), B 20-22 (2), Overlap 19-21 (2)
	gen := fmt.Sprintf("/api/events/%d/generate", s.event)

	// v1 est indisponible de 18h à 20h : ni A ni Overlap (19-21) ne lui conviennent.
	v1.expect(200, "PUT", fmt.Sprintf("/api/events/%d/preferences", s.event), map[string]any{
		"unavailabilities": []map[string]string{{"start_time": "2026-06-01T18:00:00Z", "end_time": "2026-06-01T20:00:00Z"}}})

	var rep struct {
		Assigned        int `json:"assigned"`
		Volunteers      int `json:"volunteers"`
		WithPreferences int `json:"with_preferences"`
		UnfilledShifts  int `json:"unfilled_shifts"`
		MissingSeats    int `json:"missing_seats"`
	}
	raw := admin.expect(200, "POST", gen, map[string]any{})
	json.Unmarshal(raw, &rep)
	if rep.Volunteers != 3 || rep.WithPreferences != 1 || rep.Assigned == 0 {
		t.Fatalf("rapport inattendu : %s", raw)
	}

	check := func(c *client, who string) []models.MyAssignment {
		var mine []models.MyAssignment
		json.Unmarshal(c.expect(200, "GET", "/api/me/assignments", nil), &mine)
		for i, a := range mine {
			for _, b := range mine[i+1:] {
				if a.StartTime < b.EndTime && a.EndTime > b.StartTime {
					t.Errorf("%s : créneaux qui se chevauchent %+v / %+v", who, a, b)
				}
			}
		}
		return mine
	}
	for _, a := range check(v1, "v1") {
		if a.ShiftID == s.shiftA || a.ShiftID == s.shiftOverlap {
			t.Errorf("v1 affecté malgré son indisponibilité : %+v", a)
		}
	}
	check(v2, "v2")
	check(v3, "v3")

	var d models.EventDetail
	json.Unmarshal(admin.expect(200, "GET", fmt.Sprintf("/api/events/%d", s.event), nil), &d)
	for _, sh := range d.Posts[0].Shifts {
		if len(sh.Volunteers) > sh.MaxVolunteers {
			t.Errorf("capacité dépassée sur %d", sh.ID)
		}
	}

	// Relancer sans remplacer ne change plus rien.
	var again struct{ Assigned int }
	json.Unmarshal(admin.expect(200, "POST", gen, map[string]any{}), &again)
	if again.Assigned != 0 {
		t.Errorf("deuxième génération : %d ajouts inattendus", again.Assigned)
	}

	// replace=true repart de zéro, y compris une affectation manuelle.
	json.Unmarshal(admin.expect(200, "GET", fmt.Sprintf("/api/events/%d", s.event), nil), &d)
	for _, sh := range d.Posts[0].Shifts {
		for _, v := range sh.Volunteers {
			admin.expect(204, "DELETE", fmt.Sprintf("/api/shifts/%d/assignments/%d", sh.ID, v.UserID), nil)
		}
	}
	admin.expect(201, "POST", fmt.Sprintf("/api/shifts/%d/assignments", s.shiftA), map[string]any{"user_id": id1})
	admin.expect(200, "POST", gen, map[string]any{"replace": true})
	for _, a := range check(v1, "v1 après replace") {
		if a.ShiftID == s.shiftA {
			t.Errorf("l'affectation manuelle sur A aurait dû être effacée par replace")
		}
	}
}

func TestAdminManagesPreferencesAndNoLoginVolunteers(t *testing.T) {
	e := newEnv(t)
	admin, _ := e.user("admin@x.fr", "admin")
	vol, _ := e.user("v@x.fr", "volunteer")
	s := e.seed(admin, true)

	// L'admin crée un bénévole qui n'utilise pas l'application.
	var ghost models.User
	json.Unmarshal(admin.expect(201, "POST", "/api/admin/users", map[string]any{"pseudo": "Camille", "phone": "0600000000"}), &ghost)
	if ghost.Role != "volunteer" || ghost.Status != "active" || !strings.HasSuffix(ghost.Email, models.NoLoginDomain) {
		t.Fatalf("profil sans compte inattendu : %+v", ghost)
	}
	admin.expect(400, "POST", "/api/admin/users", map[string]any{"pseudo": "  "})
	vol.expect(403, "POST", "/api/admin/users", map[string]any{"pseudo": "X"})
	// Impossible de se connecter avec ce profil.
	e.anon().expect(401, "POST", "/api/auth/login", map[string]string{"email": ghost.Email, "password": ""})

	// L'admin saisit ses préférences à sa place (même sur une soirée non publiée).
	hidden := e.seed(admin, false)
	pp := func(ev, uid int64) string { return fmt.Sprintf("/api/admin/events/%d/preferences/%d", ev, uid) }
	body := map[string]any{"post_ids": []int64{hidden.post}, "unavailabilities": []map[string]string{
		{"start_time": "2026-06-01T18:00:00Z", "end_time": "2026-06-01T19:00:00Z"}}}
	admin.expect(200, "PUT", pp(hidden.event, ghost.ID), body)
	var got models.Preferences
	json.Unmarshal(admin.expect(200, "GET", pp(hidden.event, ghost.ID), nil), &got)
	if len(got.PostIDs) != 1 || len(got.Unavailabilities) != 1 {
		t.Fatalf("préférences non enregistrées : %+v", got)
	}
	var all map[int64]models.Preferences
	json.Unmarshal(admin.expect(200, "GET", fmt.Sprintf("/api/admin/events/%d/preferences", hidden.event), nil), &all)
	if len(all[ghost.ID].PostIDs) != 1 {
		t.Fatalf("synthèse admin inattendue : %+v", all)
	}
	vol.expect(403, "PUT", pp(hidden.event, ghost.ID), body)
	admin.expect(404, "GET", pp(hidden.event, 9999), nil)
	admin.expect(400, "PUT", pp(hidden.event, ghost.ID), map[string]any{"post_ids": []int64{s.post}}) // poste d'une autre soirée

	// Les profils sans compte sont pris en compte par la génération.
	admin.expect(200, "PUT", pp(s.event, ghost.ID), map[string]any{"post_ids": []int64{s.post}})
	var rep struct {
		Volunteers      int `json:"volunteers"`
		WithPreferences int `json:"with_preferences"`
	}
	json.Unmarshal(admin.expect(200, "POST", fmt.Sprintf("/api/events/%d/generate", s.event), map[string]any{}), &rep)
	if rep.Volunteers != 2 || rep.WithPreferences != 1 {
		t.Errorf("rapport inattendu : %+v", rep)
	}
}

func TestRestrictedPostOnlyForVolunteersWhoChoseIt(t *testing.T) {
	e := newEnv(t)
	admin, _ := e.user("admin@x.fr", "admin")
	free, freeID := e.user("free@x.fr", "volunteer") // aucune préférence
	tech, techID := e.user("tech@x.fr", "volunteer") // a choisi la régie
	s := e.seed(admin, true)

	// Le poste devient « sur sélection » : la valeur est conservée par l'API.
	admin.expect(200, "PUT", fmt.Sprintf("/api/posts/%d", s.post), map[string]any{"name": "Régie/Son", "restricted": true})
	var d models.EventDetail
	json.Unmarshal(admin.expect(200, "GET", fmt.Sprintf("/api/events/%d", s.event), nil), &d)
	if !d.Posts[0].Restricted {
		t.Fatalf("le poste devrait être restreint : %+v", d.Posts[0])
	}
	tech.expect(200, "PUT", fmt.Sprintf("/api/events/%d/preferences", s.event), map[string]any{"post_ids": []int64{s.post}})

	admin.expect(200, "POST", fmt.Sprintf("/api/events/%d/generate", s.event), map[string]any{})
	var mineFree, mineTech []models.MyAssignment
	json.Unmarshal(free.expect(200, "GET", "/api/me/assignments", nil), &mineFree)
	json.Unmarshal(tech.expect(200, "GET", "/api/me/assignments", nil), &mineTech)
	if len(mineFree) != 0 {
		t.Errorf("le bénévole sans préférence ne doit pas être sur un poste restreint : %+v (id %d)", mineFree, freeID)
	}
	if len(mineTech) == 0 {
		t.Errorf("le bénévole qui a choisi le poste devrait être affecté (id %d)", techID)
	}
	// L'inscription manuelle reste possible pour le bénévole sans préférence.
	free.expect(201, "POST", fmt.Sprintf("/api/shifts/%d/signup", s.shiftOverlap), nil)
}

func TestGenerateCreatesShiftsFromPostSettings(t *testing.T) {
	e := newEnv(t)
	admin, _ := e.user("admin@x.fr", "admin")
	for i := 1; i <= 4; i++ {
		e.user(fmt.Sprintf("v%d@x.fr", i), "volunteer")
	}
	// Soirée sans aucun créneau (cas réel : tout doit être créé par la génération).
	var ev models.Event
	json.Unmarshal(admin.expect(201, "POST", "/api/events", map[string]any{
		"title": "Grosse soirée", "date_start": "2026-06-01T18:00:00Z", "date_end": "2026-06-02T04:00:00Z", "is_published": true}), &ev)
	var bar, light models.Post
	json.Unmarshal(admin.expect(201, "POST", fmt.Sprintf("/api/events/%d/posts", ev.ID), map[string]any{
		"name": "Bar", "staff": 2, "max_shift_minutes": 120,
		"cover_start": "2026-06-01T22:00:00Z", "cover_end": "2026-06-02T04:00:00Z"}), &bar)
	json.Unmarshal(admin.expect(201, "POST", fmt.Sprintf("/api/events/%d/posts", ev.ID), map[string]any{"name": "Light"}), &light) // non réglé
	gen := fmt.Sprintf("/api/events/%d/generate", ev.ID)
	postPath := func(id int64) string { return fmt.Sprintf("/api/posts/%d", id) }

	// Validation des réglages.
	admin.expect(400, "PUT", postPath(bar.ID), map[string]any{"name": "Bar", "staff": 2, "max_shift_minutes": 5})
	admin.expect(400, "PUT", postPath(bar.ID), map[string]any{"name": "Bar", "staff": -1})
	admin.expect(400, "PUT", postPath(bar.ID), map[string]any{"name": "Bar", "cover_start": "2026-06-02T04:00:00Z", "cover_end": "2026-06-01T22:00:00Z"})

	type report struct {
		Created int `json:"created_shifts"`
		Total   int `json:"total_shifts"`
		Assign  int `json:"assigned"`
		Missing int `json:"missing_seats"`
	}
	var rep report
	json.Unmarshal(admin.expect(200, "POST", gen, map[string]any{}), &rep)
	if rep.Created != 3 || rep.Total != 3 || rep.Assign != 6 || rep.Missing != 0 {
		t.Fatalf("rapport inattendu : %+v", rep)
	}

	var d models.EventDetail
	json.Unmarshal(admin.expect(200, "GET", fmt.Sprintf("/api/events/%d", ev.ID), nil), &d)
	barShifts := d.Posts[0].Shifts
	if len(barShifts) != 3 || len(d.Posts[1].Shifts) != 0 {
		t.Fatalf("3 créneaux sur le Bar, aucun sur Light attendus : %+v", d.Posts)
	}
	want := []string{"2026-06-01T22:00:00Z", "2026-06-02T00:00:00Z", "2026-06-02T02:00:00Z", "2026-06-02T04:00:00Z"}
	for i, sh := range barShifts {
		if sh.StartTime != want[i] || sh.EndTime != want[i+1] || sh.MaxVolunteers != 2 || len(sh.Volunteers) != 2 {
			t.Errorf("créneau %d inattendu : %+v", i, sh)
		}
	}
	// Personne n'enchaîne deux créneaux du Bar : on change de personne.
	for i := 1; i < len(barShifts); i++ {
		for _, a := range barShifts[i-1].Volunteers {
			for _, b := range barShifts[i].Volunteers {
				if a.UserID == b.UserID {
					t.Errorf("%s enchaîne deux créneaux du Bar", a.Pseudo)
				}
			}
		}
	}

	// Relancer ne duplique rien.
	json.Unmarshal(admin.expect(200, "POST", gen, map[string]any{}), &rep)
	if rep.Created != 0 || rep.Total != 3 || rep.Assign != 0 {
		t.Errorf("relance sans remplacement : %+v", rep)
	}
	// Repartir de zéro recrée les créneaux sans doublons.
	json.Unmarshal(admin.expect(200, "POST", gen, map[string]any{"replace": true}), &rep)
	if rep.Created != 3 || rep.Total != 3 || rep.Assign != 6 {
		t.Errorf("relance avec remplacement : %+v", rep)
	}
}
