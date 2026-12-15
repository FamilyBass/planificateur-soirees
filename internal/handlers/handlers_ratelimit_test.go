package handlers_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"

	"family-planning/internal/auth"
)

// loginFrom tente une connexion en se faisant passer (via l'en-tête posé par
// Cloudflare) pour l'IP donnée ; le serveur de test écoute en loopback.
func (e *env) loginFrom(ip, email, password string) (int, http.Header) {
	e.t.Helper()
	b, _ := json.Marshal(map[string]string{"email": email, "password": password})
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/auth/login", bytes.NewReader(b))
	req.Header.Set("CF-Connecting-IP", ip)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	return resp.StatusCode, resp.Header
}

func TestLoginBlockedAfterRepeatedFailures(t *testing.T) {
	e := newEnv(t)
	e.user("vol@x.fr", "volunteer")

	for i := 0; i < 5; i++ {
		if code, _ := e.loginFrom("203.0.113.1", "vol@x.fr", "mauvais"); code != 401 {
			t.Fatalf("échec %d : attendu 401, reçu %d", i+1, code)
		}
	}
	// Même avec le bon mot de passe, l'IP fautive est bloquée.
	code, h := e.loginFrom("203.0.113.1", "vol@x.fr", "password123")
	if code != 429 {
		t.Fatalf("attendu 429 après 5 échecs, reçu %d", code)
	}
	if h.Get("Retry-After") == "" {
		t.Fatal("Retry-After attendu")
	}
	// Le vrai utilisateur, depuis une autre IP, n'est pas verrouillé par l'attaquant.
	if code, _ := e.loginFrom("203.0.113.2", "vol@x.fr", "password123"); code != 200 {
		t.Fatalf("connexion légitime depuis une autre IP : attendu 200, reçu %d", code)
	}
}

func TestLoginBlockAlsoAppliesToUnknownEmails(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < 5; i++ {
		e.loginFrom("203.0.113.3", "inconnu@x.fr", "mauvais")
	}
	// Même réponse que pour un email existant : le blocage ne révèle pas si le compte existe.
	if code, _ := e.loginFrom("203.0.113.3", "inconnu@x.fr", "mauvais"); code != 429 {
		t.Fatalf("attendu 429, reçu %d", code)
	}
}

func TestLoginSuccessResetsFailures(t *testing.T) {
	e := newEnv(t)
	e.user("ok@x.fr", "volunteer")
	for i := 0; i < 4; i++ {
		e.loginFrom("203.0.113.4", "ok@x.fr", "mauvais")
	}
	if code, _ := e.loginFrom("203.0.113.4", "ok@x.fr", "password123"); code != 200 {
		t.Fatalf("attendu 200, reçu %d", code)
	}
	for i := 0; i < 4; i++ {
		if code, _ := e.loginFrom("203.0.113.4", "ok@x.fr", "mauvais"); code != 401 {
			t.Fatalf("après un succès le compteur repart de zéro : attendu 401, reçu %d", code)
		}
	}
}

func TestLoginRateLimitPerIP(t *testing.T) {
	e := newEnv(t)
	got429 := false
	for i := 0; i < 15; i++ {
		// Emails distincts : seule la limite par IP peut s'appliquer.
		code, _ := e.loginFrom("203.0.113.5", "u"+string(rune('a'+i))+"@x.fr", "mauvais")
		if code == 429 {
			got429 = true
			if i < 10 {
				t.Fatalf("limite atteinte trop tôt (tentative %d)", i+1)
			}
		}
	}
	if !got429 {
		t.Fatal("la limite par IP aurait dû s'appliquer")
	}
	if code, _ := e.loginFrom("203.0.113.6", "ua@x.fr", "mauvais"); code != 401 {
		t.Fatalf("une autre IP ne doit pas être limitée, reçu %d", code)
	}
}

func TestRegistrationIsNotRateLimited(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < 12; i++ {
		email := "n" + string(rune('a'+i)) + "@x.fr"
		e.anon().expect(201, "POST", "/api/auth/register",
			map[string]string{"pseudo": "p" + email, "email": email, "password": "password123"})
	}
}

func TestBurnPasswordDoesNotPanic(t *testing.T) {
	auth.BurnPassword("x")
	auth.BurnPassword("")
}
