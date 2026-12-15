package handlers

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Limites de la connexion (le bcrypt est coûteux sur un Raspberry Pi 3 : sans
// limite, quelques requêtes par seconde suffisent à saturer le processeur).
const (
	loginPerIP        = 10               // tentatives de connexion par IP...
	loginPerIPWindow  = time.Minute      // ...par minute
	failPerEmailIP    = 5                // échecs consécutifs pour un même email depuis une même IP
	failPerEmail      = 30               // échecs consécutifs sur un même email, toutes IP confondues
	failWindow        = 15 * time.Minute // durée de blocage après dépassement
	maxTrackedEntries = 10000            // garde-fou mémoire
)

type window struct {
	n     int
	reset time.Time
}

// counter compte des événements par clé dans une fenêtre de temps fixe.
type counter struct {
	mu  sync.Mutex
	m   map[string]*window
	max int
	per time.Duration
	now func() time.Time
}

func newCounter(max int, per time.Duration) *counter {
	return &counter{m: map[string]*window{}, max: max, per: per, now: time.Now}
}

// sweep supprime les fenêtres expirées (appelé sous verrou).
func (c *counter) sweep(now time.Time) {
	for k, w := range c.m {
		if !now.Before(w.reset) {
			delete(c.m, k)
		}
	}
}

// hit enregistre un événement ; ok vaut false une fois la limite dépassée.
func (c *counter) hit(key string) (ok bool, retry time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	w := c.m[key]
	if w == nil || !now.Before(w.reset) {
		if len(c.m) >= maxTrackedEntries {
			c.sweep(now)
		}
		w = &window{reset: now.Add(c.per)}
		c.m[key] = w
	}
	w.n++
	return w.n <= c.max, w.reset.Sub(now)
}

// blocked indique si la clé a atteint sa limite (sans rien compter).
func (c *counter) blocked(key string) (bool, time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	w := c.m[key]
	if w == nil || !now.Before(w.reset) || w.n < c.max {
		return false, 0
	}
	return true, w.reset.Sub(now)
}

func (c *counter) clear(key string) {
	c.mu.Lock()
	delete(c.m, key)
	c.mu.Unlock()
}

// loginGuard regroupe les protections de la route de connexion.
type loginGuard struct {
	perIP        *counter // toute tentative, par IP
	failsEmailIP *counter // échecs par (email, IP)
	failsEmail   *counter // échecs par email, toutes IP confondues
}

func newLoginGuard() *loginGuard {
	return &loginGuard{
		perIP:        newCounter(loginPerIP, loginPerIPWindow),
		failsEmailIP: newCounter(failPerEmailIP, failWindow),
		failsEmail:   newCounter(failPerEmail, failWindow),
	}
}

// before est appelé avant toute vérification de mot de passe.
func (g *loginGuard) before(ip, email string) (ok bool, retry time.Duration) {
	if ok, retry := g.perIP.hit(ip); !ok {
		return false, retry
	}
	if b, retry := g.failsEmailIP.blocked(email + "|" + ip); b {
		return false, retry
	}
	if b, retry := g.failsEmail.blocked(email); b {
		return false, retry
	}
	return true, 0
}

func (g *loginGuard) failure(ip, email string) {
	g.failsEmailIP.hit(email + "|" + ip)
	g.failsEmail.hit(email)
}

func (g *loginGuard) success(ip, email string) {
	g.failsEmailIP.clear(email + "|" + ip)
	g.failsEmail.clear(email)
}

// normEmail borne la taille des clés (un attaquant pourrait envoyer 1 Mo d'« email »).
func normEmail(email string) string {
	email = strings.ToLower(strings.TrimSpace(email))
	if len(email) > 254 {
		email = email[:254]
	}
	return email
}

// clientIP renvoie l'IP du visiteur. L'application n'écoute qu'en local derrière
// cloudflared : si la connexion vient du loopback, l'en-tête CF-Connecting-IP
// (posé par Cloudflare) est fiable. Sinon on utilise l'adresse de la connexion,
// un client direct ne pouvant pas se faire passer pour une autre IP.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		if cf := net.ParseIP(strings.TrimSpace(r.Header.Get("CF-Connecting-IP"))); cf != nil {
			return cf.String()
		}
	}
	return host
}
