package handlers

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strings"
	"time"

	"family-planning/internal/auth"
	"family-planning/internal/models"
	"family-planning/internal/planner"
)

const maxUnavailabilities = 100

// visibleEvent charge la soirée ; un non-admin ne voit pas une soirée non publiée.
func (a *API) visibleEvent(w http.ResponseWriter, r *http.Request) (*models.Event, bool) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return nil, false
	}
	ev, err := a.Store.EventByID(id)
	if err != nil {
		fail(w, err)
		return nil, false
	}
	if u := auth.UserFrom(r.Context()); u.Role != "admin" && !ev.IsPublished {
		writeErr(w, http.StatusNotFound, models.ErrNotFound.Error())
		return nil, false
	}
	return ev, true
}

func (a *API) getPreferences(w http.ResponseWriter, r *http.Request) {
	ev, ok := a.visibleEvent(w, r)
	if !ok {
		return
	}
	a.sendPreferences(w, ev.ID, auth.UserFrom(r.Context()).ID)
}

func (a *API) setPreferences(w http.ResponseWriter, r *http.Request) {
	ev, ok := a.visibleEvent(w, r)
	if !ok {
		return
	}
	a.storePreferences(w, r, ev.ID, auth.UserFrom(r.Context()).ID)
}

// targetVolunteer vérifie la soirée et le bénévole visés par une route admin.
func (a *API) targetVolunteer(w http.ResponseWriter, r *http.Request) (eventID, userID int64, ok bool) {
	ev, ok := a.visibleEvent(w, r)
	if !ok {
		return 0, 0, false
	}
	uid, ok := pathID(w, r, "userId")
	if !ok {
		return 0, 0, false
	}
	u, err := a.Store.UserByID(uid)
	if err != nil {
		fail(w, err)
		return 0, 0, false
	}
	if u.Status != "active" || u.Role == "viewer" {
		writeErr(w, http.StatusBadRequest, "seuls les comptes actifs volunteer/admin ont des préférences")
		return 0, 0, false
	}
	return ev.ID, u.ID, true
}

// Routes admin : consulter / saisir les préférences d'un bénévole à sa place
// (utile pour ceux qui n'utilisent pas l'application).
func (a *API) getUserPreferences(w http.ResponseWriter, r *http.Request) {
	if eid, uid, ok := a.targetVolunteer(w, r); ok {
		a.sendPreferences(w, eid, uid)
	}
}

func (a *API) setUserPreferences(w http.ResponseWriter, r *http.Request) {
	if eid, uid, ok := a.targetVolunteer(w, r); ok {
		a.storePreferences(w, r, eid, uid)
	}
}

// allPreferences : préférences de tous les bénévoles d'une soirée, par id d'utilisateur.
func (a *API) allPreferences(w http.ResponseWriter, r *http.Request) {
	ev, ok := a.visibleEvent(w, r)
	if !ok {
		return
	}
	all, err := a.Store.AllPreferences(ev.ID)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, all)
}

func (a *API) sendPreferences(w http.ResponseWriter, eventID, userID int64) {
	p, err := a.Store.GetPreferences(eventID, userID)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (a *API) storePreferences(w http.ResponseWriter, r *http.Request, eventID, userID int64) {
	var in models.Preferences
	if !decode(w, r, &in) {
		return
	}
	if len(in.Unavailabilities) > maxUnavailabilities {
		writeErr(w, http.StatusBadRequest, "trop de plages d'indisponibilité")
		return
	}
	for i, tr := range in.Unavailabilities {
		s, err := models.NormalizeTime(tr.StartTime)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		e, err := models.NormalizeTime(tr.EndTime)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		if e <= s {
			writeErr(w, http.StatusBadRequest, "la fin d'une indisponibilité doit être après son début")
			return
		}
		in.Unavailabilities[i] = models.TimeRange{StartTime: s, EndTime: e}
	}
	if err := a.Store.SetPreferences(eventID, userID, &in); err != nil {
		if err == models.ErrNotFound {
			writeErr(w, http.StatusBadRequest, "poste inconnu pour cette soirée")
			return
		}
		fail(w, err)
		return
	}
	a.sendPreferences(w, eventID, userID)
}

// maxBlocksPerPost borne le nombre de créneaux créés d'un coup pour un poste.
const maxBlocksPerPost = 500

// createAutoShifts crée, pour chaque poste réglé (staff > 0), les créneaux qui
// manquent sur sa plage à couvrir, découpés selon sa durée maximale, puis
// renvoie la soirée à jour. Les créneaux déjà présents sont conservés.
func (a *API) createAutoShifts(eventID int64, report *GenerateReport) (*models.EventDetail, error) {
	d, err := a.Store.EventDetail(eventID)
	if err != nil {
		return nil, err
	}
	parse := func(s string) time.Time { t, _ := time.Parse(models.TimeLayout, s); return t }
	var toCreate []models.Shift
	for _, p := range d.Posts {
		if p.Staff <= 0 {
			continue
		}
		window := planner.Range{Start: parse(d.DateStart), End: parse(d.DateEnd)}
		if p.CoverStart != "" && p.CoverEnd != "" {
			window = planner.Range{Start: parse(p.CoverStart), End: parse(p.CoverEnd)}
		}
		var existing []planner.Range
		for _, s := range p.Shifts {
			existing = append(existing, planner.Range{Start: parse(s.StartTime), End: parse(s.EndTime)})
		}
		blocks := planner.Slice(window, existing, time.Duration(p.MaxShiftMinutes)*time.Minute)
		if len(blocks) > maxBlocksPerPost {
			blocks = blocks[:maxBlocksPerPost]
		}
		for _, b := range blocks {
			toCreate = append(toCreate, models.Shift{PostID: p.ID, MaxVolunteers: p.Staff,
				StartTime: b.Start.UTC().Format(models.TimeLayout), EndTime: b.End.UTC().Format(models.TimeLayout)})
		}
	}
	if len(toCreate) == 0 {
		return d, nil
	}
	if err := a.Store.CreateShifts(toCreate); err != nil {
		return nil, err
	}
	report.CreatedShifts = len(toCreate)
	return a.Store.EventDetail(eventID)
}

// GenerateReport résume ce qu'a fait la génération automatique.
type GenerateReport struct {
	CreatedShifts   int           `json:"created_shifts"`   // créneaux créés d'après les réglages des postes
	TotalShifts     int           `json:"total_shifts"`     // créneaux de la soirée après génération
	Assigned        int           `json:"assigned"`         // inscriptions créées
	Volunteers      int           `json:"volunteers"`       // bénévoles pris en compte
	WithPreferences int           `json:"with_preferences"` // dont ayant saisi des préférences
	UnfilledShifts  int           `json:"unfilled_shifts"`  // créneaux restés incomplets
	MissingSeats    int           `json:"missing_seats"`    // places restant à pourvoir
	Gaps            []planner.Gap `json:"gaps"`
}

// generatePlanning remplit automatiquement les créneaux d'une soirée à partir des
// préférences des bénévoles actifs. replace=true efface d'abord toutes les
// inscriptions existantes de la soirée ; sinon elles sont conservées.
func (a *API) generatePlanning(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		Replace bool `json:"replace"`
	}
	if r.ContentLength != 0 && !decode(w, r, &in) {
		return
	}
	if _, err := a.Store.EventByID(id); err != nil {
		fail(w, err)
		return
	}
	if in.Replace {
		// Repartir de zéro : inscriptions effacées, et créneaux des postes réglés
		// pour la génération automatique recréés d'après leurs réglages.
		if err := a.Store.ClearEventAssignments(id); err != nil {
			fail(w, err)
			return
		}
		if err := a.Store.DeleteAutoShifts(id); err != nil {
			fail(w, err)
			return
		}
	}
	report := GenerateReport{Gaps: []planner.Gap{}}
	d, err := a.createAutoShifts(id, &report)
	if err != nil {
		fail(w, err)
		return
	}
	users, err := a.Store.ListUsers("active")
	if err != nil {
		fail(w, err)
		return
	}
	prefs, err := a.Store.AllPreferences(id)
	if err != nil {
		fail(w, err)
		return
	}

	parse := func(s string) time.Time { t, _ := time.Parse(models.TimeLayout, s); return t }
	var input planner.Input
	for _, u := range users {
		if u.Role != "volunteer" {
			continue
		}
		v := planner.Volunteer{ID: u.ID, Posts: map[int64]bool{}}
		if p := prefs[u.ID]; p != nil {
			report.WithPreferences++
			for _, pid := range p.PostIDs {
				v.Posts[pid] = true
			}
			for _, tr := range p.Unavailabilities {
				v.Unavailable = append(v.Unavailable, planner.Range{Start: parse(tr.StartTime), End: parse(tr.EndTime)})
			}
		}
		input.Volunteers = append(input.Volunteers, v)
	}
	report.Volunteers = len(input.Volunteers)
	for _, p := range d.Posts {
		for _, s := range p.Shifts {
			ps := planner.Shift{ID: s.ID, PostID: p.ID, Restricted: p.Restricted, NoBackToBack: p.MaxShiftMinutes > 0, Capacity: s.MaxVolunteers,
				Range: planner.Range{Start: parse(s.StartTime), End: parse(s.EndTime)}}
			for _, v := range s.Volunteers {
				ps.Assigned = append(ps.Assigned, v.UserID)
			}
			input.Shifts = append(input.Shifts, ps)
		}
	}

	for _, p := range d.Posts {
		report.TotalShifts += len(p.Shifts)
	}
	res := planner.Generate(input)
	missing := map[int64]int{}
	for _, g := range res.Unfilled {
		missing[g.ShiftID] = g.Missing
	}
	for _, pr := range res.Pairs {
		// Assign revérifie capacité et chevauchement : si quelqu'un s'est inscrit
		// entre-temps, la place est simplement laissée vide.
		switch err := a.Store.Assign(pr.ShiftID, pr.UserID); err {
		case nil:
			report.Assigned++
		case models.ErrShiftFull, models.ErrOverlap, models.ErrAlreadyAssign:
			missing[pr.ShiftID]++
		default:
			fail(w, err)
			return
		}
	}
	for _, p := range d.Posts {
		for _, s := range p.Shifts {
			if m := missing[s.ID]; m > 0 {
				report.Gaps = append(report.Gaps, planner.Gap{ShiftID: s.ID, Missing: m})
				report.UnfilledShifts++
				report.MissingSeats += m
			}
		}
	}
	writeJSON(w, http.StatusOK, report)
}

// createUser : un admin ajoute un bénévole qui n'utilise pas l'application.
// Le profil est actif mais sans possibilité de connexion (adresse factice et
// mot de passe aléatoire inconnu de tous) ; il sert à saisir ses préférences et
// à l'affecter dans le planning.
func (a *API) createUser(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Pseudo string `json:"pseudo"`
		Phone  string `json:"phone"`
	}
	if !decode(w, r, &in) {
		return
	}
	pseudo := strings.TrimSpace(in.Pseudo)
	if pseudo == "" {
		writeErr(w, http.StatusBadRequest, "pseudo requis")
		return
	}
	rnd := make([]byte, 24)
	if _, err := rand.Read(rnd); err != nil {
		fail(w, err)
		return
	}
	hash, err := auth.HashPassword(hex.EncodeToString(rnd[:16]))
	if err != nil {
		fail(w, err)
		return
	}
	u, err := a.Store.CreateUser(pseudo, "sc-"+hex.EncodeToString(rnd[16:])+models.NoLoginDomain,
		strings.TrimSpace(in.Phone), hash, "volunteer", "active")
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, u)
}
