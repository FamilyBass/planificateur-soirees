// Package pdfexport génère le planning global d'une soirée au format PDF
// (A4 paysage, pensé pour l'impression), en Go pur.
package pdfexport

import (
	"bytes"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/go-pdf/fpdf"

	"family-planning/internal/models"
)

// Même palette que la vue « Planning global » du frontend.
var palette = [][3]int{
	{225, 29, 46}, {37, 99, 235}, {22, 163, 74}, {217, 119, 6},
	{147, 51, 234}, {8, 145, 178}, {219, 39, 119}, {101, 163, 13},
}

var (
	jours = [...]string{"Dim", "Lun", "Mar", "Mer", "Jeu", "Ven", "Sam"}
	mois  = [...]string{"janv.", "févr.", "mars", "avr.", "mai", "juin", "juil.", "août", "sept.", "oct.", "nov.", "déc."}
)

const (
	marginX  = 10.0
	marginY  = 12.0
	pageW    = 297.0
	pageH    = 210.0
	contentW = pageW - 2*marginX
	lineH    = 5.2
	footerH  = 10.0
)

// Build produit le PDF du planning de la soirée, les heures étant affichées dans loc.
func Build(ev *models.EventDetail, loc *time.Location, now time.Time) ([]byte, error) {
	r := &renderer{loc: loc}
	r.pdf = fpdf.New("L", "mm", "A4", "")
	r.pdf.SetMargins(marginX, marginY, marginX)
	r.pdf.SetAutoPageBreak(false, 0)
	r.tr = r.pdf.UnicodeTranslatorFromDescriptor("") // cp1252 : accents français OK
	r.pdf.SetTitle(ev.Title+" - planning", true)
	r.pdf.SetCreator("Family Planning", true)
	r.pdf.AliasNbPages("{nb}")
	r.pdf.SetFooterFunc(func() {
		r.pdf.SetY(-footerH)
		r.pdf.SetFont("Helvetica", "", 8)
		r.pdf.SetTextColor(120, 120, 120)
		r.pdf.CellFormat(contentW/2, 5, r.tr("Généré le "+r.dateTime(now)), "", 0, "L", false, 0, "")
		r.pdf.CellFormat(contentW/2, 5, fmt.Sprintf("Page %d/{nb}", r.pdf.PageNo()), "", 0, "R", false, 0, "")
	})

	r.pdf.AddPage()
	r.header(ev)
	r.byPost(ev)
	r.byPerson(ev)

	var buf bytes.Buffer
	if err := r.pdf.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

type renderer struct {
	pdf *fpdf.Fpdf
	tr  func(string) string
	loc *time.Location
}

func (r *renderer) parse(s string) time.Time {
	t, err := time.Parse(models.TimeLayout, s)
	if err != nil {
		return time.Time{}
	}
	return t.In(r.loc)
}

func (r *renderer) day(t time.Time) string {
	return fmt.Sprintf("%s %d %s", jours[t.Weekday()], t.Day(), mois[t.Month()-1])
}

func (r *renderer) dateTime(t time.Time) string {
	t = t.In(r.loc)
	return fmt.Sprintf("%s %02d:%02d", r.day(t), t.Hour(), t.Minute())
}

// slot : « Sam 14 déc. 22:00 – 02:00 » (ou « 22:00 – 02:00 » si withDay est faux).
func (r *renderer) slot(start, end string, withDay bool) string {
	s, e := r.parse(start), r.parse(end)
	out := fmt.Sprintf("%02d:%02d - %02d:%02d", s.Hour(), s.Minute(), e.Hour(), e.Minute())
	if withDay {
		out = r.day(s) + "  " + out
	}
	if s.YearDay() != e.YearDay() || s.Year() != e.Year() {
		out += " (+1j)"
	}
	return out
}

func (r *renderer) header(ev *models.EventDetail) {
	p := r.pdf
	p.SetFont("Helvetica", "B", 20)
	p.SetTextColor(20, 20, 20)
	p.CellFormat(contentW, 9, r.tr(ev.Title), "", 1, "L", false, 0, "")
	p.SetFont("Helvetica", "", 10)
	p.SetTextColor(90, 90, 90)
	info := r.dateTime(r.parse(ev.DateStart)) + "  >  " + r.dateTime(r.parse(ev.DateEnd))
	if ev.Location != "" {
		info += "   |   " + ev.Location
	}
	p.CellFormat(contentW, 5, r.tr(info), "", 1, "L", false, 0, "")
	if ev.Description != "" {
		p.MultiCell(contentW, 4.6, r.tr(ev.Description), "", "L", false)
	}
	p.Ln(3)
}

// ensure saute de page si h mm ne tiennent plus ; renvoie vrai si une page a été ajoutée.
func (r *renderer) ensure(h float64) bool {
	if r.pdf.GetY()+h <= pageH-footerH-2 {
		return false
	}
	r.pdf.AddPage()
	return true
}

func (r *renderer) section(title string, c [3]int) {
	p := r.pdf
	r.ensure(lineH * 3)
	p.SetFillColor(c[0], c[1], c[2])
	p.SetTextColor(255, 255, 255)
	p.SetFont("Helvetica", "B", 12)
	p.CellFormat(contentW, 7, "  "+r.tr(title), "", 1, "L", true, 0, "")
}

func (r *renderer) colHeader(widths []float64, labels []string) {
	p := r.pdf
	p.SetFillColor(235, 235, 235)
	p.SetTextColor(60, 60, 60)
	p.SetFont("Helvetica", "B", 9)
	for i, l := range labels {
		p.CellFormat(widths[i], 6, " "+r.tr(l), "B", 0, "L", true, 0, "")
	}
	p.Ln(-1)
}

// wrap découpe s (UTF-8) en lignes tenant dans w mm ; les lignes renvoyées sont déjà en cp1252.
func (r *renderer) wrap(s string, w float64) []string {
	var out []string
	cur := ""
	fits := func(t string) bool { return r.pdf.GetStringWidth(t) <= w }
	flush := func() {
		out = append(out, cur)
		cur = ""
	}
	for _, word := range strings.Fields(r.tr(s)) {
		cand := word
		if cur != "" {
			cand = cur + " " + word
		}
		if fits(cand) {
			cur = cand
			continue
		}
		if cur != "" {
			flush()
		}
		// mot plus long que la cellule : découpe caractère par caractère (cp1252 = 1 octet / caractère)
		for len(word) > 0 && !fits(word) {
			n := 1
			for n < len(word) && fits(word[:n+1]) {
				n++
			}
			cur = word[:n]
			flush()
			word = word[n:]
		}
		cur = word
	}
	if cur != "" || len(out) == 0 {
		flush()
	}
	return out
}

// row dessine une ligne dont la hauteur s'adapte à la cellule la plus longue.
func (r *renderer) row(widths []float64, cells []string, bold []bool, fill bool, redraw func()) {
	p := r.pdf
	p.SetFont("Helvetica", "", 9)
	lines := make([][]string, len(cells))
	maxN := 1
	for i, c := range cells {
		ls := r.wrap(c, widths[i]-2)
		lines[i] = ls
		if len(ls) > maxN {
			maxN = len(ls)
		}
	}
	h := float64(maxN)*lineH + 1.6
	if r.ensure(h) && redraw != nil {
		redraw()
	}
	x, y := marginX, p.GetY()
	if fill {
		p.SetFillColor(247, 247, 247)
		p.Rect(x, y, contentW, h, "F")
	}
	p.SetDrawColor(220, 220, 220)
	p.Line(x, y+h, x+contentW, y+h)
	p.SetTextColor(30, 30, 30)
	for i, ls := range lines {
		style := ""
		if bold != nil && bold[i] {
			style = "B"
		}
		p.SetFont("Helvetica", style, 9)
		for j, l := range ls {
			p.SetXY(x+1, y+0.8+float64(j)*lineH)
			p.CellFormat(widths[i]-2, lineH, l, "", 0, "L", false, 0, "")
		}
		x += widths[i]
	}
	p.SetXY(marginX, y+h)
}

// multiDay indique si la soirée s'étale sur plusieurs jours calendaires (alors on affiche le jour).
func (r *renderer) multiDay(ev *models.EventDetail) bool {
	var first, last time.Time
	for _, p := range ev.Posts {
		for _, s := range p.Shifts {
			st, en := r.parse(s.StartTime), r.parse(s.EndTime)
			if first.IsZero() || st.Before(first) {
				first = st
			}
			if en.After(last) {
				last = en
			}
		}
	}
	return !first.IsZero() && (first.YearDay() != last.YearDay() || first.Year() != last.Year())
}

func (r *renderer) empty(msg string) {
	r.pdf.SetFont("Helvetica", "I", 10)
	r.pdf.SetTextColor(120, 120, 120)
	r.pdf.CellFormat(contentW, 8, r.tr(msg), "", 1, "L", false, 0, "")
}

func (r *renderer) byPost(ev *models.EventDetail) {
	withDay := r.multiDay(ev)
	widths := []float64{60, 25, contentW - 85}
	labels := []string{"Horaire", "Inscrits", "Bénévoles"}
	found := false
	for pi, post := range ev.Posts {
		if len(post.Shifts) == 0 {
			continue
		}
		found = true
		title := post.Name
		if post.Description != "" {
			title += "  -  " + post.Description
		}
		r.section(title, palette[pi%len(palette)])
		r.colHeader(widths, labels)
		redraw := func() {
			r.section(post.Name+" (suite)", palette[pi%len(palette)])
			r.colHeader(widths, labels)
		}
		shifts := append([]models.ShiftView(nil), post.Shifts...)
		sort.SliceStable(shifts, func(i, j int) bool { return shifts[i].StartTime < shifts[j].StartTime })
		for i, s := range shifts {
			names := ""
			for k, v := range s.Volunteers {
				if k > 0 {
					names += ", "
				}
				names += v.Pseudo
			}
			if names == "" {
				names = "-"
			}
			r.row(widths,
				[]string{r.slot(s.StartTime, s.EndTime, withDay), fmt.Sprintf("%d / %d", len(s.Volunteers), s.MaxVolunteers), names},
				[]bool{true, len(s.Volunteers) >= s.MaxVolunteers, false}, i%2 == 1, redraw)
		}
		r.pdf.Ln(4)
	}
	if !found {
		r.empty("Aucun créneau défini pour cette soirée.")
	}
}

func (r *renderer) byPerson(ev *models.EventDetail) {
	type item struct{ post, start, end string }
	people := map[int64]*struct {
		pseudo string
		items  []item
	}{}
	for _, post := range ev.Posts {
		for _, s := range post.Shifts {
			for _, v := range s.Volunteers {
				if people[v.UserID] == nil {
					people[v.UserID] = &struct {
						pseudo string
						items  []item
					}{pseudo: v.Pseudo}
				}
				people[v.UserID].items = append(people[v.UserID].items, item{post.Name, s.StartTime, s.EndTime})
			}
		}
	}
	if len(people) == 0 {
		return
	}
	list := make([]*struct {
		pseudo string
		items  []item
	}, 0, len(people))
	for _, p := range people {
		sort.Slice(p.items, func(i, j int) bool { return p.items[i].start < p.items[j].start })
		list = append(list, p)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].pseudo < list[j].pseudo })

	r.pdf.AddPage()
	withDay := r.multiDay(ev)
	widths := []float64{70, 60, contentW - 130}
	labels := []string{"Bénévole", "Poste", "Horaire"}
	head := func() {
		r.section("Planning par bénévole", [3]int{40, 40, 40})
		r.colHeader(widths, labels)
	}
	head()
	for i, p := range list {
		for j, it := range p.items {
			name := ""
			if j == 0 {
				name = p.pseudo
			}
			r.row(widths, []string{name, it.post, r.slot(it.start, it.end, withDay)}, []bool{true, false, false}, i%2 == 1, head)
		}
	}
}
