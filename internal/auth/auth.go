// Package auth : hachage des mots de passe, sessions par cookie HttpOnly,
// middlewares de statut/rôle et bootstrap du premier admin.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"family-planning/internal/models"
)

const (
	CookieName  = "fp_session"
	SessionTTL  = 14 * 24 * time.Hour
	MinPassword = 8
)

type ctxKey struct{}

type Manager struct {
	Store  *models.Store
	Secret string
	Secure bool
}

func HashPassword(pw string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
	return string(b), err
}

func CheckPassword(hash, pw string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw)) == nil
}

var (
	dummyOnce sync.Once
	dummyHash []byte
)

// BurnPassword effectue un calcul bcrypt factice, pour qu'un email inconnu
// coûte le même temps qu'un mot de passe erroné (pas de détection par chronométrage).
func BurnPassword(pw string) {
	dummyOnce.Do(func() { dummyHash, _ = bcrypt.GenerateFromPassword([]byte("inutilisé"), bcrypt.DefaultCost) })
	_ = bcrypt.CompareHashAndPassword(dummyHash, []byte(pw))
}

func (m *Manager) hashToken(tok string) string {
	sum := sha256.Sum256([]byte(m.Secret + ":" + tok))
	return hex.EncodeToString(sum[:])
}

// StartSession crée une session et pose le cookie.
func (m *Manager) StartSession(w http.ResponseWriter, userID int64) error {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return err
	}
	tok := base64.RawURLEncoding.EncodeToString(raw)
	exp := time.Now().Add(SessionTTL)
	if err := m.Store.CreateSession(m.hashToken(tok), userID, exp); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name: CookieName, Value: tok, Path: "/", Expires: exp,
		HttpOnly: true, Secure: m.Secure, SameSite: http.SameSiteLaxMode,
	})
	return nil
}

func (m *Manager) EndSession(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(CookieName); err == nil {
		_ = m.Store.DeleteSession(m.hashToken(c.Value))
	}
	http.SetCookie(w, &http.Cookie{
		Name: CookieName, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: m.Secure, SameSite: http.SameSiteLaxMode,
	})
}

// CurrentUser renvoie l'utilisateur de la session, ou nil.
func (m *Manager) CurrentUser(r *http.Request) *models.User {
	c, err := r.Cookie(CookieName)
	if err != nil {
		return nil
	}
	u, err := m.Store.UserBySession(m.hashToken(c.Value))
	if err != nil {
		return nil
	}
	return u
}

func UserFrom(ctx context.Context) *models.User {
	u, _ := ctx.Value(ctxKey{}).(*models.User)
	return u
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

// Require exige une session valide, un compte actif et (si roles non vide)
// l'un des rôles listés.
func (m *Manager) Require(roles ...string) func(http.HandlerFunc) http.HandlerFunc {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			u := m.CurrentUser(r)
			if u == nil {
				writeErr(w, http.StatusUnauthorized, "authentification requise")
				return
			}
			if u.Status != "active" {
				writeErr(w, http.StatusForbidden, "compte en attente de validation")
				return
			}
			if len(roles) > 0 {
				ok := false
				for _, role := range roles {
					if u.Role == role {
						ok = true
						break
					}
				}
				if !ok {
					writeErr(w, http.StatusForbidden, "droits insuffisants")
					return
				}
			}
			next(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, u)))
		}
	}
}

// Bootstrap crée le premier admin s'il n'en existe aucun.
func Bootstrap(store *models.Store, email, password, pseudo string) error {
	has, err := store.HasAdmin()
	if err != nil {
		return err
	}
	if has {
		return nil
	}
	if email == "" || password == "" {
		log.Println("aucun admin en base et FAMILY_PLANNING_ADMIN_EMAIL/PASSWORD non définis")
		return nil
	}
	hash, err := HashPassword(password)
	if err != nil {
		return err
	}
	_, err = store.CreateUser(pseudo, email, "", hash, "admin", "active")
	if errors.Is(err, models.ErrEmailTaken) {
		// Un compte existe déjà avec cet email : on le promeut.
		u, e := store.UserByEmail(email)
		if e != nil {
			return e
		}
		if e := store.SetRole(u.ID, "admin"); e != nil {
			return e
		}
		_, e = store.DB.Exec(`UPDATE users SET status='active' WHERE id=?`, u.ID)
		return e
	}
	if err == nil {
		log.Printf("admin initial créé : %s", email)
	}
	return err
}
