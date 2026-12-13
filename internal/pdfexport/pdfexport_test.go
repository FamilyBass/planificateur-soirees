package pdfexport_test

import (
	"bytes"
	"fmt"
	"os"
	"testing"
	"time"

	"family-planning/internal/models"
	"family-planning/internal/pdfexport"
)

func sample(posts, shiftsPer int) *models.EventDetail {
	ev := &models.EventDetail{Event: models.Event{
		Title: "Soirée d'été – Éléphant Électro", DateStart: "2026-06-13T18:00:00Z", DateEnd: "2026-06-14T04:00:00Z",
		Location: "Hangar n°3", Description: "Apportez vos bouchons d'oreilles."}}
	for p := 0; p < posts; p++ {
		pv := models.PostView{Post: models.Post{ID: int64(p + 1), Name: fmt.Sprintf("Poste %d", p+1)}}
		for s := 0; s < shiftsPer; s++ {
			st := time.Date(2026, 6, 13, 18, 0, 0, 0, time.UTC).Add(time.Duration(s) * 2 * time.Hour)
			sv := models.ShiftView{Shift: models.Shift{ID: int64(p*100 + s), StartTime: st.Format(models.TimeLayout),
				EndTime: st.Add(2 * time.Hour).Format(models.TimeLayout), MaxVolunteers: 3}}
			for v := 0; v < s%4; v++ {
				sv.Volunteers = append(sv.Volunteers, models.Volunteer{UserID: int64(v + 1), Pseudo: fmt.Sprintf("Bénévole%d", v+1)})
			}
			pv.Shifts = append(pv.Shifts, sv)
		}
		ev.Posts = append(ev.Posts, pv)
	}
	return ev
}

func TestBuild(t *testing.T) {
	loc, _ := time.LoadLocation("Europe/Paris")
	for name, ev := range map[string]*models.EventDetail{
		"vide":   {Event: models.Event{Title: "Vide", DateStart: "2026-06-13T18:00:00Z", DateEnd: "2026-06-14T04:00:00Z"}},
		"normal": sample(3, 4),
		"gros":   sample(9, 5), // force plusieurs pages
	} {
		b, err := pdfexport.Build(ev, loc, time.Now())
		if err != nil {
			t.Fatalf("%s : %v", name, err)
		}
		if !bytes.HasPrefix(b, []byte("%PDF-")) {
			t.Fatalf("%s : pas un PDF", name)
		}
		if dir := os.Getenv("PDF_OUT"); dir != "" {
			os.WriteFile(dir+"/"+name+".pdf", b, 0o644)
		}
	}
}
