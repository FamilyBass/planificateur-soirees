package ics

import (
	"strings"
	"testing"
	"time"
)

func TestBuild(t *testing.T) {
	st := time.Date(2026, 6, 1, 20, 0, 0, 0, time.UTC)
	out := Build("Mon planning", []Event{{
		UID: "a@x", Start: st, End: st.Add(2 * time.Hour),
		Summary: "Bar, soirée; é", Location: "Salle\nA", Description: strings.Repeat("é", 100),
	}}, st)
	for _, want := range []string{
		"BEGIN:VCALENDAR\r\n", "DTSTART:20260601T200000Z\r\n", "DTEND:20260601T220000Z\r\n",
		`SUMMARY:Bar\, soirée\; é` + "\r\n", `LOCATION:Salle\nA` + "\r\n", "END:VCALENDAR\r\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("manque %q dans\n%s", want, out)
		}
	}
	for _, l := range strings.Split(out, "\r\n") {
		if len(l) > 75 {
			t.Errorf("ligne trop longue (%d): %q", len(l), l)
		}
	}
}
