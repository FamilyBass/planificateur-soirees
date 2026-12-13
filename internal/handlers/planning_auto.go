package handlers

import (
	"net/http"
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
	p, err := a.Store.GetPreferences(ev.ID, auth.UserFrom(r.Context()).ID)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (a *API) setPreferences(w http.ResponseWriter, r *http.Request) {
	ev, ok := a.visibleEvent(w, r)
	if !ok {
		return
	}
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
	if err := a.Store.SetPreferences(ev.ID, auth.UserFrom(r.Context()).ID, &in); err != nil {
		if err == models.ErrNotFound {
			writeErr(w, http.StatusBadRequest, "poste inconnu pour cette soirée")
			return
		}
		fail(w, err)
		return
	}
	p, err := a.Store.GetPreferences(ev.ID, auth.UserFrom(r.Context()).ID)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// GenerateReport résume ce qu'a fait la génération automatique.
type GenerateReport struct {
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
		if err := a.Store.ClearEventAssignments(id); err != nil {
			fail(w, err)
			return
		}
	}
	d, err := a.Store.EventDetail(id)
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
	report := GenerateReport{Gaps: []planner.Gap{}}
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
			ps := planner.Shift{ID: s.ID, PostID: p.ID, Capacity: s.MaxVolunteers,
				Range: planner.Range{Start: parse(s.StartTime), End: parse(s.EndTime)}}
			for _, v := range s.Volunteers {
				ps.Assigned = append(ps.Assigned, v.UserID)
			}
			input.Shifts = append(input.Shifts, ps)
		}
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
