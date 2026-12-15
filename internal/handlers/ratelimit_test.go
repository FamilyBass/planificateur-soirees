package handlers

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCounterWindowAndBlocking(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	c := newCounter(3, time.Minute)
	c.now = func() time.Time { return now }

	for i := 1; i <= 3; i++ {
		if ok, _ := c.hit("k"); !ok {
			t.Fatalf("hit %d refusé trop tôt", i)
		}
	}
	if b, _ := c.blocked("k"); !b {
		t.Fatal("la clé aurait dû être bloquée à la limite")
	}
	if ok, retry := c.hit("k"); ok || retry <= 0 {
		t.Fatalf("4e hit doit être refusé avec un délai, ok=%v retry=%v", ok, retry)
	}
	if b, _ := c.blocked("autre"); b {
		t.Fatal("une autre clé ne doit pas être bloquée")
	}

	now = now.Add(time.Minute + time.Second)
	if b, _ := c.blocked("k"); b {
		t.Fatal("la fenêtre expirée doit débloquer")
	}
	if ok, _ := c.hit("k"); !ok {
		t.Fatal("après expiration le compteur repart de zéro")
	}

	c.clear("k")
	if _, still := c.m["k"]; still {
		t.Fatal("clear doit supprimer la clé")
	}
}

func TestCounterSweepsExpiredWhenFull(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	c := newCounter(1, time.Minute)
	c.now = func() time.Time { return now }
	for i := 0; i < maxTrackedEntries; i++ {
		c.hit(string(rune('a'+i%26)) + time.Duration(i).String())
	}
	now = now.Add(2 * time.Minute)
	c.hit("nouvelle")
	if len(c.m) != 1 {
		t.Fatalf("les entrées expirées auraient dû être purgées, reste %d", len(c.m))
	}
}

func TestLoginGuard(t *testing.T) {
	g := newLoginGuard()

	// 5 échecs pour (email, IP) puis blocage, sans bloquer une autre IP.
	for i := 0; i < failPerEmailIP; i++ {
		if ok, _ := g.before("1.1.1.1", "a@x.fr"); !ok {
			t.Fatalf("tentative %d refusée trop tôt", i+1)
		}
		g.failure("1.1.1.1", "a@x.fr")
	}
	if ok, _ := g.before("1.1.1.1", "a@x.fr"); ok {
		t.Fatal("la 6e tentative depuis la même IP doit être bloquée")
	}
	if ok, _ := g.before("2.2.2.2", "a@x.fr"); !ok {
		t.Fatal("une autre IP ne doit pas être bloquée par les échecs de la première (pas de verrouillage du compte par un tiers)")
	}

	// Un succès remet les échecs à zéro.
	g.success("1.1.1.1", "a@x.fr")
	if ok, _ := g.before("1.1.1.1", "a@x.fr"); !ok {
		t.Fatal("un succès doit lever le blocage")
	}

	// Blocage global par email quand les échecs viennent de nombreuses IP.
	for i := 0; i < failPerEmail; i++ {
		g.failure(string(rune('A'+i%26))+time.Duration(i).String(), "b@x.fr")
	}
	if ok, _ := g.before("9.9.9.9", "b@x.fr"); ok {
		t.Fatal("trop d'échecs sur un email, toutes IP confondues, doivent bloquer")
	}
}

func TestLoginGuardPerIPLimit(t *testing.T) {
	g := newLoginGuard()
	for i := 0; i < loginPerIP; i++ {
		if ok, _ := g.before("3.3.3.3", "x@x.fr"); !ok {
			t.Fatalf("tentative %d refusée trop tôt", i+1)
		}
	}
	if ok, _ := g.before("3.3.3.3", "y@x.fr"); ok {
		t.Fatal("la limite par IP doit s'appliquer quel que soit l'email")
	}
	if ok, _ := g.before("4.4.4.4", "x@x.fr"); !ok {
		t.Fatal("une autre IP ne doit pas être limitée")
	}
}

func TestClientIP(t *testing.T) {
	req := func(remote, cf string) *http.Request {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = remote
		if cf != "" {
			r.Header.Set("CF-Connecting-IP", cf)
		}
		return r
	}
	cases := []struct{ name, remote, cf, want string }{
		{"loopback + en-tête Cloudflare", "127.0.0.1:5000", "203.0.113.7", "203.0.113.7"},
		{"loopback IPv6 + en-tête", "[::1]:5000", "203.0.113.8", "203.0.113.8"},
		{"loopback sans en-tête", "127.0.0.1:5000", "", "127.0.0.1"},
		{"loopback, en-tête invalide", "127.0.0.1:5000", "pas-une-ip", "127.0.0.1"},
		{"client direct : en-tête usurpé ignoré", "198.51.100.4:5000", "203.0.113.9", "198.51.100.4"},
	}
	for _, c := range cases {
		if got := clientIP(req(c.remote, c.cf)); got != c.want {
			t.Errorf("%s : attendu %s, reçu %s", c.name, c.want, got)
		}
	}
}
