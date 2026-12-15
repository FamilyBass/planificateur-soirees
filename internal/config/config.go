// Package config charge la configuration depuis les variables d'environnement.
package config

import (
	"crypto/rand"
	"encoding/hex"
	"os"
)

type Config struct {
	Addr          string
	DBPath        string
	SessionSecret string
	SecureCookies bool
	CookieDomain  string
	AdminEmail    string
	AdminPassword string
	AdminPseudo   string
}

func getenv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// Load lit l'environnement. Sans FAMILY_PLANNING_SESSION_SECRET un secret
// aléatoire est généré (les sessions sont stockées en base, le secret n'est
// utilisé que pour le hachage des jetons).
func Load() Config {
	secret := os.Getenv("FAMILY_PLANNING_SESSION_SECRET")
	if secret == "" {
		b := make([]byte, 32)
		_, _ = rand.Read(b)
		secret = hex.EncodeToString(b)
	}
	return Config{
		Addr:          getenv("FAMILY_PLANNING_ADDR", ":8080"),
		DBPath:        getenv("FAMILY_PLANNING_DB", "family-planning.db"),
		SessionSecret: secret,
		SecureCookies: os.Getenv("FAMILY_PLANNING_SECURE_COOKIES") == "true",
		// Ex. ".familybass.com" pour partager la session avec le téléchargeur.
		CookieDomain: os.Getenv("FAMILY_PLANNING_COOKIE_DOMAIN"),
		AdminEmail:    os.Getenv("FAMILY_PLANNING_ADMIN_EMAIL"),
		AdminPassword: os.Getenv("FAMILY_PLANNING_ADMIN_PASSWORD"),
		AdminPseudo:   getenv("FAMILY_PLANNING_ADMIN_PSEUDO", "admin"),
	}
}
