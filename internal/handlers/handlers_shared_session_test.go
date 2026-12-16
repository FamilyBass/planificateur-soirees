package handlers_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"family-planning/internal/auth"
	"family-planning/internal/database"
	"family-planning/internal/handlers"
	"family-planning/internal/models"
)

// Session partagée avec le téléchargeur (playlist-downloader) : cookie posé sur
// le domaine parent et contrat de GET /api/auth/me.

func newDomainServer(t *testing.T, domain string) (*httptest.Server, *models.Store) {
	t.Helper()
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	store := models.NewStore(db)
	mgr := &auth.Manager{Store: store, Secret: "test", Domain: domain}
	srv := httptest.NewServer(handlers.NewServer(store, mgr, nil))
	t.Cleanup(srv.Close)
	return srv, store
}

func login(t *testing.T, srv *httptest.Server, store *models.Store, email, role string) *http.Response {
	t.Helper()
	h, _ := auth.HashPassword("password123")
	if _, err := store.CreateUser(email, email, "0600000000", h, role, "active"); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]string{"email": email, "password": "password123"})
	resp, err := http.Post(srv.URL+"/api/auth/login", "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("login : %d", resp.StatusCode)
	}
	return resp
}

func sessionSetCookie(resp *http.Response) string {
	for _, v := range resp.Header.Values("Set-Cookie") {
		if strings.HasPrefix(v, auth.CookieName+"=") {
			return v
		}
	}
	return ""
}

func TestSessionCookieDomain(t *testing.T) {
	srv, store := newDomainServer(t, ".familybass.com")
	sc := sessionSetCookie(login(t, srv, store, "a@x.fr", "volunteer"))
	if !strings.Contains(sc, "Domain=familybass.com") || !strings.Contains(sc, "HttpOnly") || !strings.Contains(sc, "SameSite=Lax") {
		t.Fatalf("cookie inattendu : %s", sc)
	}

	// Sans domaine configuré : cookie limité à l'hôte (comportement historique).
	srv2, store2 := newDomainServer(t, "")
	if sc := sessionSetCookie(login(t, srv2, store2, "b@x.fr", "volunteer")); strings.Contains(sc, "Domain=") {
		t.Fatalf("aucun domaine attendu : %s", sc)
	}
}

func TestLogoutClearsHostAndDomainCookies(t *testing.T) {
	srv, _ := newDomainServer(t, ".familybass.com")
	resp, err := http.Post(srv.URL+"/api/auth/logout", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	var hostOnly, shared bool
	for _, v := range resp.Header.Values("Set-Cookie") {
		if !strings.HasPrefix(v, auth.CookieName+"=") || !strings.Contains(v, "Max-Age=0") {
			continue
		}
		if strings.Contains(v, "Domain=familybass.com") {
			shared = true
		} else {
			hostOnly = true
		}
	}
	if !hostOnly || !shared {
		t.Fatalf("les deux variantes doivent être effacées : %v", resp.Header.Values("Set-Cookie"))
	}
}

// Session ouverte avant l'activation du domaine (cookie limité à l'hôte) :
// /api/auth/me repose le même jeton sur le domaine partagé, sans nouvelle
// connexion, pour que le téléchargeur reconnaisse l'utilisateur.
func TestMeUpgradesHostOnlyCookie(t *testing.T) {
	srvOld, store := newDomainServer(t, "")
	var tok string
	for _, c := range login(t, srvOld, store, "e@x.fr", "volunteer").Cookies() {
		if c.Name == auth.CookieName {
			tok = c.Value
		}
	}
	// Même base, domaine désormais configuré (redémarrage avec la variable).
	mgr := &auth.Manager{Store: store, Secret: "test", Domain: ".familybass.com"}
	srv := httptest.NewServer(handlers.NewServer(store, mgr, nil))
	defer srv.Close()

	me := func(cookie string) *http.Response {
		req, _ := http.NewRequest("GET", srv.URL+"/api/auth/me", nil)
		req.Header.Set("Cookie", cookie)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp
	}
	resp := me(auth.CookieName + "=" + tok)
	sc := sessionSetCookie(resp)
	if resp.StatusCode != 200 || !strings.HasPrefix(sc, auth.CookieName+"="+tok+";") || !strings.Contains(sc, "Domain=familybass.com") || !strings.Contains(sc, "HttpOnly") {
		t.Fatalf("cookie partagé attendu avec le même jeton : %d %s", resp.StatusCode, sc)
	}
	if sc := sessionSetCookie(me(auth.CookieName + "=inconnu")); sc != "" {
		t.Fatalf("aucun cookie pour une session invalide : %s", sc)
	}
	// Sans domaine configuré : rien à mettre à niveau.
	if sc := sessionSetCookie(func() *http.Response {
		req, _ := http.NewRequest("GET", srvOld.URL+"/api/auth/me", nil)
		req.Header.Set("Cookie", auth.CookieName+"="+tok)
		r, _ := http.DefaultClient.Do(req)
		r.Body.Close()
		return r
	}()); sc != "" {
		t.Fatalf("aucun cookie sans domaine : %s", sc)
	}
}

// Un ancien cookie (invalide) limité à l'hôte peut précéder le cookie partagé :
// la session valide doit quand même être reconnue.
func TestCurrentUserWithSeveralCookies(t *testing.T) {
	srv, store := newDomainServer(t, ".familybass.com")
	resp := login(t, srv, store, "c@x.fr", "volunteer")
	var good *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == auth.CookieName {
			good = c
		}
	}
	req, _ := http.NewRequest("GET", srv.URL+"/api/auth/me", nil)
	req.Header.Set("Cookie", auth.CookieName+"=perime; "+auth.CookieName+"="+good.Value)
	r2, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	r2.Body.Close()
	if r2.StatusCode != 200 {
		t.Fatalf("attendu 200, reçu %d", r2.StatusCode)
	}
}

// Contrat consommé par le téléchargeur : GET /api/auth/me renvoie au moins
// id, pseudo, role et status. Ces champs ne doivent jamais être renommés ni
// supprimés (seuls des ajouts sont permis).
func TestMeContractForDownloader(t *testing.T) {
	srv, store := newDomainServer(t, ".familybass.com")
	resp := login(t, srv, store, "d@x.fr", "volunteer")
	req, _ := http.NewRequest("GET", srv.URL+"/api/auth/me", nil)
	for _, c := range resp.Cookies() {
		req.AddCookie(c)
	}
	r2, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer r2.Body.Close()
	var got map[string]any
	if err := json.NewDecoder(r2.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if _, ok := got["id"].(float64); !ok {
		t.Errorf("id numérique attendu : %v", got)
	}
	for k, want := range map[string]string{"pseudo": "d@x.fr", "role": "volunteer", "status": "active"} {
		if got[k] != want {
			t.Errorf("%s : attendu %q, reçu %v", k, want, got[k])
		}
	}
	if _, leaked := got["password_hash"]; leaked {
		t.Error("le hash du mot de passe ne doit jamais sortir")
	}
}
