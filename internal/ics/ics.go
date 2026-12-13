// Package ics génère des fichiers iCalendar (RFC 5545) minimalistes.
package ics

import (
	"strings"
	"time"
)

// Event est un événement de calendrier (heures en UTC).
type Event struct {
	UID         string
	Start, End  time.Time
	Summary     string
	Location    string
	Description string
}

const stamp = "20060102T150405Z"

// Build renvoie un calendrier complet (lignes séparées par CRLF).
func Build(name string, events []Event, now time.Time) string {
	var b strings.Builder
	line := func(s string) { b.WriteString(fold(s)); b.WriteString("\r\n") }
	line("BEGIN:VCALENDAR")
	line("VERSION:2.0")
	line("PRODID:-//Family Planning//FR")
	line("CALSCALE:GREGORIAN")
	line("METHOD:PUBLISH")
	line("X-WR-CALNAME:" + escape(name))
	for _, e := range events {
		line("BEGIN:VEVENT")
		line("UID:" + e.UID)
		line("DTSTAMP:" + now.UTC().Format(stamp))
		line("DTSTART:" + e.Start.UTC().Format(stamp))
		line("DTEND:" + e.End.UTC().Format(stamp))
		line("SUMMARY:" + escape(e.Summary))
		if e.Location != "" {
			line("LOCATION:" + escape(e.Location))
		}
		if e.Description != "" {
			line("DESCRIPTION:" + escape(e.Description))
		}
		line("END:VEVENT")
	}
	line("END:VCALENDAR")
	return b.String()
}

func escape(s string) string {
	s = strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\r\n", `\n`, "\n", `\n`, "\r", "").Replace(s)
	return s
}

// fold coupe les lignes à 75 octets max (sans couper un caractère UTF-8).
func fold(s string) string {
	if len(s) <= 75 {
		return s
	}
	var b strings.Builder
	n, limit := 0, 75
	for _, r := range s {
		sz := len(string(r))
		if n+sz > limit {
			b.WriteString("\r\n ")
			n, limit = 1, 75
		}
		b.WriteRune(r)
		n += sz
	}
	return b.String()
}

// Filename nettoie un nom pour Content-Disposition (extension .ics).
func Filename(s string) string { return Slug(s) + ".ics" }

// Slug réduit un texte à [a-z0-9-] (« planning » si rien d'exploitable).
func Slug(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			if b.Len() > 0 && !strings.HasSuffix(b.String(), "-") {
				b.WriteByte('-')
			}
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		out = "planning"
	}
	return out
}
