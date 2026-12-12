package handlers

import (
	"io/fs"
	"net/http"

	"family-planning/internal/auth"
	"family-planning/internal/models"
)

// NewServer assemble l'API et le frontend (static peut être nil dans les tests).
func NewServer(store *models.Store, a *auth.Manager, static fs.FS) http.Handler {
	mux := http.NewServeMux()
	New(store, a).Routes(mux)
	if static != nil {
		mux.Handle("/", SPA(static))
	}
	return securityHeaders(mux)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}
