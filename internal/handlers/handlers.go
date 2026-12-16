// Package handlers expose l'API REST JSON (/api/...).
package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // fuseaux horaires embarqués (le Pi peut ne pas avoir /usr/share/zoneinfo)

	"family-planning/internal/auth"
	"family-planning/internal/ics"
	"family-planning/internal/models"
	"family-planning/internal/pdfexport"
)

type API struct {
	Store *models.Store
	Auth  *auth.Manager
	guard *loginGuard
}

func New(store *models.Store, a *auth.Manager) *API {
	return &API{Store: store, Auth: a, guard: newLoginGuard()}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeErr(w, http.StatusBadRequest, "JSON invalide")
		return false
	}
	return true
}

func pathID(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "identifiant invalide")
		return 0, false
	}
	return id, true
}

// fail traduit une erreur métier en réponse HTTP.
func fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, models.ErrNotFound):
		writeErr(w, http.StatusNotFound, err.Error())
	case errors.Is(err, models.ErrEmailTaken), errors.Is(err, models.ErrShiftFull),
		errors.Is(err, models.ErrOverlap), errors.Is(err, models.ErrAlreadyAssign),
		errors.Is(err, models.ErrLastAdmin):
		writeErr(w, http.StatusConflict, err.Error())
	default:
		writeErr(w, http.StatusInternalServerError, "erreur interne")
	}
}

// Routes enregistre toutes les routes API sur le mux.
func (a *API) Routes(mux *http.ServeMux) {
	any_ := a.Auth.Require()
	admin := a.Auth.Require("admin")
	vol := a.Auth.Require("volunteer")

	mux.HandleFunc("POST /api/auth/register", a.register)
	mux.HandleFunc("POST /api/auth/login", a.login)
	mux.HandleFunc("POST /api/auth/logout", a.logout)
	mux.HandleFunc("GET /api/auth/me", a.me)

	mux.HandleFunc("GET /api/events", any_(a.listEvents))
	mux.HandleFunc("GET /api/events/{id}", any_(a.getEvent))
	mux.HandleFunc("GET /api/events/{id}/planning.pdf", any_(a.eventPlanningPDF))
	mux.HandleFunc("GET /api/me/assignments", any_(a.myAssignments))
	mux.HandleFunc("GET /api/me/calendar.ics", any_(a.myCalendar))
	mux.HandleFunc("GET /api/me/shifts/{id}/calendar.ics", any_(a.myShiftCalendar))

	mux.HandleFunc("GET /api/events/{id}/preferences", vol(a.getPreferences))
	mux.HandleFunc("PUT /api/events/{id}/preferences", vol(a.setPreferences))
	mux.HandleFunc("POST /api/events/{id}/generate", admin(a.generatePlanning))

	mux.HandleFunc("POST /api/shifts/{id}/signup", vol(a.signup))
	mux.HandleFunc("DELETE /api/shifts/{id}/signup", vol(a.unsignup))

	mux.HandleFunc("POST /api/events", admin(a.createEvent))
	mux.HandleFunc("PUT /api/events/{id}", admin(a.updateEvent))
	mux.HandleFunc("DELETE /api/events/{id}", admin(a.deleteEvent))
	mux.HandleFunc("POST /api/events/{id}/posts", admin(a.createPost))
	mux.HandleFunc("PUT /api/posts/{id}", admin(a.updatePost))
	mux.HandleFunc("DELETE /api/posts/{id}", admin(a.deletePost))
	mux.HandleFunc("POST /api/posts/{id}/shifts", admin(a.createShift))
	mux.HandleFunc("PUT /api/shifts/{id}", admin(a.updateShift))
	mux.HandleFunc("DELETE /api/shifts/{id}", admin(a.deleteShift))
	mux.HandleFunc("POST /api/shifts/{id}/assignments", admin(a.adminAssign))
	mux.HandleFunc("DELETE /api/shifts/{id}/assignments/{userId}", admin(a.adminUnassign))

	mux.HandleFunc("GET /api/admin/users", admin(a.listUsers))
	mux.HandleFunc("POST /api/admin/users", admin(a.createUser))
	mux.HandleFunc("GET /api/admin/events/{id}/preferences", admin(a.allPreferences))
	mux.HandleFunc("GET /api/admin/events/{id}/preferences/{userId}", admin(a.getUserPreferences))
	mux.HandleFunc("PUT /api/admin/events/{id}/preferences/{userId}", admin(a.setUserPreferences))
	mux.HandleFunc("POST /api/admin/users/purge", admin(a.purgeUsers))
	mux.HandleFunc("POST /api/admin/users/{id}/approve", admin(a.approveUser))
	mux.HandleFunc("POST /api/admin/users/{id}/reject", admin(a.rejectUser))
	mux.HandleFunc("PUT /api/admin/users/{id}/role", admin(a.setRole))
	mux.HandleFunc("DELETE /api/admin/users/{id}", admin(a.deleteUser))
}

// ---------- Auth ----------

func (a *API) register(w http.ResponseWriter, r *http.Request) {
	var in struct{ Pseudo, Email, Phone, Password string }
	if !decode(w, r, &in) {
		return
	}
	in.Pseudo, in.Email = strings.TrimSpace(in.Pseudo), strings.TrimSpace(in.Email)
	if in.Pseudo == "" {
		writeErr(w, http.StatusBadRequest, "pseudo requis")
		return
	}
	if _, err := mail.ParseAddress(in.Email); err != nil {
		writeErr(w, http.StatusBadRequest, "email invalide")
		return
	}
	if len(in.Password) < auth.MinPassword {
		writeErr(w, http.StatusBadRequest, "mot de passe trop court (8 caractères minimum)")
		return
	}
	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		fail(w, err)
		return
	}
	// Toute demande publique est 'pending' ; le rôle définitif est choisi par l'admin.
	if _, err := a.Store.CreateUser(in.Pseudo, in.Email, strings.TrimSpace(in.Phone), hash, "viewer", "pending"); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"status": "pending"})
}

func (a *API) login(w http.ResponseWriter, r *http.Request) {
	var in struct{ Email, Password string }
	if !decode(w, r, &in) {
		return
	}
	ip, email := clientIP(r), normEmail(in.Email)
	if ok, retry := a.guard.before(ip, email); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
		writeErr(w, http.StatusTooManyRequests,
			fmt.Sprintf("trop de tentatives, réessayez dans %d min", int(retry.Minutes())+1))
		return
	}
	u, err := a.Store.UserByEmail(strings.TrimSpace(in.Email))
	if err != nil {
		auth.BurnPassword(in.Password) // même durée qu'un mot de passe faux : pas de détection d'emails
		a.guard.failure(ip, email)
		writeErr(w, http.StatusUnauthorized, "identifiants incorrects")
		return
	}
	if !auth.CheckPassword(u.PasswordHash, in.Password) {
		a.guard.failure(ip, email)
		writeErr(w, http.StatusUnauthorized, "identifiants incorrects")
		return
	}
	a.guard.success(ip, email)
	if u.Status != "active" {
		writeErr(w, http.StatusForbidden, "compte en attente de validation par un organisateur")
		return
	}
	if err := a.Auth.StartSession(w, u.ID); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, u)
}

func (a *API) logout(w http.ResponseWriter, r *http.Request) {
	a.Auth.EndSession(w, r)
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) me(w http.ResponseWriter, r *http.Request) {
	u := a.Auth.CurrentUser(r)
	if u == nil || u.Status != "active" {
		writeErr(w, http.StatusUnauthorized, "non connecté")
		return
	}
	// Chargé à chaque ouverture du planning : met à niveau les anciens cookies
	// limités à l'hôte pour que le téléchargeur reconnaisse la session.
	a.Auth.ShareSession(w, r)
	writeJSON(w, http.StatusOK, u)
}

// ---------- Lecture ----------

func (a *API) listEvents(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFrom(r.Context())
	evs, err := a.Store.ListEvents(u.Role != "admin")
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, evs)
}

func (a *API) getEvent(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	d, err := a.Store.EventDetail(id)
	if err != nil {
		fail(w, err)
		return
	}
	if u := auth.UserFrom(r.Context()); u.Role != "admin" && !d.IsPublished {
		writeErr(w, http.StatusNotFound, models.ErrNotFound.Error())
		return
	}
	writeJSON(w, http.StatusOK, d)
}

// eventPlanningPDF : planning global d'une soirée en PDF (A4 paysage, imprimable).
// Le paramètre ?tz=<fuseau IANA> fixe le fuseau d'affichage des heures (défaut : Europe/Paris).
func (a *API) eventPlanningPDF(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	d, err := a.Store.EventDetail(id)
	if err != nil {
		fail(w, err)
		return
	}
	if u := auth.UserFrom(r.Context()); u.Role != "admin" && !d.IsPublished {
		writeErr(w, http.StatusNotFound, models.ErrNotFound.Error())
		return
	}
	loc, err := time.LoadLocation(r.URL.Query().Get("tz"))
	if err != nil || r.URL.Query().Get("tz") == "" {
		if loc, err = time.LoadLocation("Europe/Paris"); err != nil {
			loc = time.UTC
		}
	}
	pdf, err := pdfexport.Build(d, loc, time.Now())
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `attachment; filename="planning-`+ics.Slug(d.Title)+`.pdf"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(pdf)
}

func (a *API) myAssignments(w http.ResponseWriter, r *http.Request) {
	list, err := a.Store.MyAssignments(auth.UserFrom(r.Context()).ID)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// serveICS construit le fichier iCalendar à partir des créneaux de l'utilisateur uniquement.
func serveICS(w http.ResponseWriter, name, file string, list []models.MyAssignment) {
	events := make([]ics.Event, 0, len(list))
	for _, m := range list {
		st, err1 := time.Parse(models.TimeLayout, m.StartTime)
		en, err2 := time.Parse(models.TimeLayout, m.EndTime)
		if err1 != nil || err2 != nil {
			continue
		}
		events = append(events, ics.Event{
			UID:         fmt.Sprintf("shift-%d-%d@family-planning", m.ShiftID, m.AssignmentID),
			Start:       st,
			End:         en,
			Summary:     m.PostName + " – " + m.EventTitle,
			Location:    m.Location,
			Description: "Poste : " + m.PostName + "\n" + "Soirée : " + m.EventTitle,
		})
	}
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.Header().Set("Content-Disposition", `inline; filename="`+file+`"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(ics.Build(name, events, time.Now())))
}

// myCalendar : tous les créneaux de l'utilisateur connecté.
func (a *API) myCalendar(w http.ResponseWriter, r *http.Request) {
	list, err := a.Store.MyAssignments(auth.UserFrom(r.Context()).ID)
	if err != nil {
		fail(w, err)
		return
	}
	serveICS(w, "Mon planning", "mon-planning.ics", list)
}

// myShiftCalendar : un seul créneau, uniquement s'il appartient à l'utilisateur connecté.
func (a *API) myShiftCalendar(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	list, err := a.Store.MyAssignments(auth.UserFrom(r.Context()).ID)
	if err != nil {
		fail(w, err)
		return
	}
	for _, m := range list {
		if m.ShiftID == id {
			serveICS(w, m.PostName+" – "+m.EventTitle, ics.Filename(m.PostName+" "+m.EventTitle), []models.MyAssignment{m})
			return
		}
	}
	writeErr(w, http.StatusNotFound, "créneau introuvable dans ton planning")
}

// ---------- Inscriptions ----------

// publishedShift vérifie que le créneau appartient à une soirée publiée.
func (a *API) publishedShift(w http.ResponseWriter, shiftID int64) bool {
	evID, err := a.Store.EventIDOfShift(shiftID)
	if err != nil {
		fail(w, err)
		return false
	}
	ev, err := a.Store.EventByID(evID)
	if err != nil {
		fail(w, err)
		return false
	}
	if !ev.IsPublished {
		writeErr(w, http.StatusNotFound, models.ErrNotFound.Error())
		return false
	}
	return true
}

func (a *API) signup(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok || !a.publishedShift(w, id) {
		return
	}
	if err := a.Store.Assign(id, auth.UserFrom(r.Context()).ID); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"status": "ok"})
}

func (a *API) unsignup(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if err := a.Store.Unassign(id, auth.UserFrom(r.Context()).ID); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) adminAssign(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		UserID int64 `json:"user_id"`
	}
	if !decode(w, r, &in) {
		return
	}
	u, err := a.Store.UserByID(in.UserID)
	if err != nil {
		fail(w, err)
		return
	}
	if u.Status != "active" || u.Role == "viewer" {
		writeErr(w, http.StatusBadRequest, "seuls les comptes actifs volunteer/admin peuvent être affectés")
		return
	}
	if err := a.Store.Assign(id, in.UserID); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"status": "ok"})
}

func (a *API) adminUnassign(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	uid, ok2 := pathID(w, r, "userId")
	if !ok || !ok2 {
		return
	}
	if err := a.Store.Unassign(id, uid); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------- Admin : soirées / postes / créneaux ----------

type eventIn struct {
	Title       string `json:"title"`
	DateStart   string `json:"date_start"`
	DateEnd     string `json:"date_end"`
	Location    string `json:"location"`
	Description string `json:"description"`
	IsPublished bool   `json:"is_published"`
}

func (in eventIn) toEvent(id int64) (*models.Event, string) {
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return nil, "titre requis"
	}
	s, err := models.NormalizeTime(in.DateStart)
	if err != nil {
		return nil, err.Error()
	}
	e, err := models.NormalizeTime(in.DateEnd)
	if err != nil {
		return nil, err.Error()
	}
	if e <= s {
		return nil, "la fin doit être après le début"
	}
	return &models.Event{ID: id, Title: title, DateStart: s, DateEnd: e,
		Location: in.Location, Description: in.Description, IsPublished: in.IsPublished}, ""
}

func (a *API) createEvent(w http.ResponseWriter, r *http.Request) {
	var in eventIn
	if !decode(w, r, &in) {
		return
	}
	ev, msg := in.toEvent(0)
	if ev == nil {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	if err := a.Store.CreateEvent(ev); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, ev)
}

func (a *API) updateEvent(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in eventIn
	if !decode(w, r, &in) {
		return
	}
	ev, msg := in.toEvent(id)
	if ev == nil {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	if err := a.Store.UpdateEvent(ev); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ev)
}

func (a *API) deleteEvent(w http.ResponseWriter, r *http.Request) { a.del(w, r, a.Store.DeleteEvent) }
func (a *API) deletePost(w http.ResponseWriter, r *http.Request)  { a.del(w, r, a.Store.DeletePost) }
func (a *API) deleteShift(w http.ResponseWriter, r *http.Request) { a.del(w, r, a.Store.DeleteShift) }

func (a *API) del(w http.ResponseWriter, r *http.Request, f func(int64) error) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if err := f(id); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type postIn struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Restricted  bool   `json:"restricted"`
	// Réglages de génération automatique.
	Staff           int    `json:"staff"`
	MaxShiftMinutes int    `json:"max_shift_minutes"`
	CoverStart      string `json:"cover_start"`
	CoverEnd        string `json:"cover_end"`
}

// toPost valide l'entrée et construit le poste (les dates de couverture sont normalisées).
func (in postIn) toPost() (*models.Post, string) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, "nom requis"
	}
	if in.Staff < 0 || in.Staff > 50 {
		return nil, "nombre de personnes invalide (0 à 50)"
	}
	if in.MaxShiftMinutes != 0 && (in.MaxShiftMinutes < 15 || in.MaxShiftMinutes > 24*60) {
		return nil, "durée maximale invalide (15 min à 24 h, ou 0 pour aucune limite)"
	}
	p := &models.Post{Name: name, Description: in.Description, Restricted: in.Restricted,
		Staff: in.Staff, MaxShiftMinutes: in.MaxShiftMinutes}
	if in.CoverStart != "" || in.CoverEnd != "" {
		cs, err := models.NormalizeTime(in.CoverStart)
		if err != nil {
			return nil, err.Error()
		}
		ce, err := models.NormalizeTime(in.CoverEnd)
		if err != nil {
			return nil, err.Error()
		}
		if ce <= cs {
			return nil, "la fin de la plage à couvrir doit être après son début"
		}
		p.CoverStart, p.CoverEnd = cs, ce
	}
	return p, ""
}

func (a *API) createPost(w http.ResponseWriter, r *http.Request) {
	eid, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in postIn
	if !decode(w, r, &in) {
		return
	}
	p, msg := in.toPost()
	if p == nil {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	if _, err := a.Store.EventByID(eid); err != nil {
		fail(w, err)
		return
	}
	p.EventID = eid
	if err := a.Store.CreatePost(p); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (a *API) updatePost(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in postIn
	if !decode(w, r, &in) {
		return
	}
	p, msg := in.toPost()
	if p == nil {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	p.ID = id
	if err := a.Store.UpdatePost(p); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

type shiftIn struct {
	StartTime     string `json:"start_time"`
	EndTime       string `json:"end_time"`
	MaxVolunteers int    `json:"max_volunteers"`
}

func (in shiftIn) toShift() (*models.Shift, string) {
	s, err := models.NormalizeTime(in.StartTime)
	if err != nil {
		return nil, err.Error()
	}
	e, err := models.NormalizeTime(in.EndTime)
	if err != nil {
		return nil, err.Error()
	}
	if e <= s {
		return nil, "la fin doit être après le début"
	}
	if in.MaxVolunteers < 1 {
		return nil, "max_volunteers doit être >= 1"
	}
	return &models.Shift{StartTime: s, EndTime: e, MaxVolunteers: in.MaxVolunteers}, ""
}

func (a *API) createShift(w http.ResponseWriter, r *http.Request) {
	pid, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in shiftIn
	if !decode(w, r, &in) {
		return
	}
	sh, msg := in.toShift()
	if sh == nil {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	if _, err := a.Store.PostByID(pid); err != nil {
		fail(w, err)
		return
	}
	sh.PostID = pid
	if err := a.Store.CreateShift(sh); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, sh)
}

func (a *API) updateShift(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in shiftIn
	if !decode(w, r, &in) {
		return
	}
	sh, msg := in.toShift()
	if sh == nil {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	sh.ID = id
	if err := a.Store.UpdateShift(sh); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sh)
}

// ---------- Admin : comptes ----------

func validRole(r string) bool { return r == "viewer" || r == "volunteer" || r == "admin" }

func (a *API) listUsers(w http.ResponseWriter, r *http.Request) {
	list, err := a.Store.ListUsers(r.URL.Query().Get("status"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *API) approveUser(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		Role string `json:"role"`
	}
	if !decode(w, r, &in) {
		return
	}
	if !validRole(in.Role) {
		writeErr(w, http.StatusBadRequest, "rôle invalide (viewer, volunteer ou admin)")
		return
	}
	if err := a.Store.Activate(id, in.Role); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "active"})
}

func (a *API) rejectUser(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	u, err := a.Store.UserByID(id)
	if err != nil {
		fail(w, err)
		return
	}
	if u.Status != "pending" {
		writeErr(w, http.StatusConflict, "seules les demandes en attente peuvent être refusées")
		return
	}
	if err := a.Store.DeleteUser(id); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) setRole(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		Role string `json:"role"`
	}
	if !decode(w, r, &in) {
		return
	}
	if !validRole(in.Role) {
		writeErr(w, http.StatusBadRequest, "rôle invalide")
		return
	}
	if err := a.Store.SetRole(id, in.Role); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) deleteUser(w http.ResponseWriter, r *http.Request) {
	a.del(w, r, a.Store.DeleteUser)
}

func (a *API) purgeUsers(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Roles []string `json:"roles"`
	}
	if !decode(w, r, &in) {
		return
	}
	for _, role := range in.Roles {
		if role != "viewer" && role != "volunteer" {
			writeErr(w, http.StatusBadRequest, "le nettoyage en lot ne concerne que viewer et volunteer")
			return
		}
	}
	n, err := a.Store.PurgeUsers(in.Roles)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"deleted": n})
}
