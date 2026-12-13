// Package models contient les structs métier et les requêtes SQL.
package models

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrNotFound      = errors.New("introuvable")
	ErrEmailTaken    = errors.New("email déjà utilisé")
	ErrLastAdmin     = errors.New("impossible de supprimer ou rétrograder le dernier admin actif")
	ErrShiftFull     = errors.New("créneau complet")
	ErrOverlap       = errors.New("chevauchement avec un autre créneau")
	ErrAlreadyAssign = errors.New("déjà inscrit à ce créneau")
)

const TimeLayout = "2006-01-02T15:04:05Z"

// NormalizeTime parse une date RFC3339 et la renvoie en UTC au format fixe,
// ce qui permet de comparer les dates comme des chaînes en SQL.
func NormalizeTime(s string) (string, error) {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return "", fmt.Errorf("date invalide %q (format RFC3339 attendu)", s)
	}
	return t.UTC().Format(TimeLayout), nil
}

type User struct {
	ID           int64  `json:"id"`
	Pseudo       string `json:"pseudo"`
	Email        string `json:"email"`
	Phone        string `json:"phone"`
	PasswordHash string `json:"-"`
	Role         string `json:"role"`
	Status       string `json:"status"`
	CreatedAt    string `json:"created_at"`
}

type Event struct {
	ID          int64  `json:"id"`
	Title       string `json:"title"`
	DateStart   string `json:"date_start"`
	DateEnd     string `json:"date_end"`
	Location    string `json:"location"`
	Description string `json:"description"`
	IsPublished bool   `json:"is_published"`
}

type Post struct {
	ID          int64  `json:"id"`
	EventID     int64  `json:"event_id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// Restricted : poste « sur sélection », attribué automatiquement aux seuls
	// bénévoles qui l'ont choisi (ex. Régie/Son, Lights).
	Restricted bool `json:"restricted"`
	// Réglages de génération automatique (voir migration 004).
	Staff           int    `json:"staff"`             // personnes en même temps (0 = poste non généré)
	MaxShiftMinutes int    `json:"max_shift_minutes"` // durée max d'un créneau (0 = sans limite)
	CoverStart      string `json:"cover_start"`       // plage à couvrir ("" = toute la soirée)
	CoverEnd        string `json:"cover_end"`
}

type Shift struct {
	ID            int64  `json:"id"`
	PostID        int64  `json:"post_id"`
	StartTime     string `json:"start_time"`
	EndTime       string `json:"end_time"`
	MaxVolunteers int    `json:"max_volunteers"`
}

// Volunteer est un inscrit visible sur un créneau.
type Volunteer struct {
	UserID int64  `json:"user_id"`
	Pseudo string `json:"pseudo"`
}

type ShiftView struct {
	Shift
	Volunteers []Volunteer `json:"volunteers"`
}

type PostView struct {
	Post
	Shifts []ShiftView `json:"shifts"`
}

type EventDetail struct {
	Event
	Posts []PostView `json:"posts"`
}

type MyAssignment struct {
	AssignmentID int64  `json:"assignment_id"`
	ShiftID      int64  `json:"shift_id"`
	StartTime    string `json:"start_time"`
	EndTime      string `json:"end_time"`
	PostName     string `json:"post_name"`
	EventID      int64  `json:"event_id"`
	EventTitle   string `json:"event_title"`
	Location     string `json:"location"`
}

type Store struct{ DB *sql.DB }

func NewStore(db *sql.DB) *Store { return &Store{DB: db} }

// ---------- Users ----------

const userCols = `id, pseudo, email, phone, password_hash, role, status, created_at`

func scanUser(r interface{ Scan(...any) error }) (*User, error) {
	var u User
	if err := r.Scan(&u.ID, &u.Pseudo, &u.Email, &u.Phone, &u.PasswordHash, &u.Role, &u.Status, &u.CreatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &u, nil
}

func (s *Store) CreateUser(pseudo, email, phone, hash, role, status string) (*User, error) {
	res, err := s.DB.Exec(`INSERT INTO users(pseudo,email,phone,password_hash,role,status) VALUES (?,?,?,?,?,?)`,
		pseudo, email, phone, hash, role, status)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return nil, ErrEmailTaken
		}
		return nil, err
	}
	id, _ := res.LastInsertId()
	return s.UserByID(id)
}

func (s *Store) UserByID(id int64) (*User, error) {
	return scanUser(s.DB.QueryRow(`SELECT `+userCols+` FROM users WHERE id=?`, id))
}

func (s *Store) UserByEmail(email string) (*User, error) {
	return scanUser(s.DB.QueryRow(`SELECT `+userCols+` FROM users WHERE email=?`, email))
}

func (s *Store) ListUsers(status string) ([]User, error) {
	q := `SELECT ` + userCols + ` FROM users`
	var args []any
	if status != "" {
		q += ` WHERE status=?`
		args = append(args, status)
	}
	q += ` ORDER BY created_at, id`
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *u)
	}
	return out, rows.Err()
}

func (s *Store) CountActiveAdmins(tx interface {
	QueryRow(string, ...any) *sql.Row
}) (int, error) {
	var n int
	err := tx.QueryRow(`SELECT COUNT(*) FROM users WHERE role='admin' AND status='active'`).Scan(&n)
	return n, err
}

// Activate passe un compte pending en active avec le rôle donné.
func (s *Store) Activate(id int64, role string) error {
	res, err := s.DB.Exec(`UPDATE users SET status='active', role=? WHERE id=? AND status='pending'`, role, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetRole change le rôle d'un compte actif (protège le dernier admin).
func (s *Store) SetRole(id int64, role string) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var cur, status string
	if err := tx.QueryRow(`SELECT role, status FROM users WHERE id=?`, id).Scan(&cur, &status); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if cur == "admin" && status == "active" && role != "admin" {
		n, err := s.CountActiveAdmins(tx)
		if err != nil {
			return err
		}
		if n <= 1 {
			return ErrLastAdmin
		}
	}
	if _, err := tx.Exec(`UPDATE users SET role=? WHERE id=?`, role, id); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteUser supprime un profil (cascade sur inscriptions et sessions).
func (s *Store) DeleteUser(id int64) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var role, status string
	if err := tx.QueryRow(`SELECT role, status FROM users WHERE id=?`, id).Scan(&role, &status); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if role == "admin" && status == "active" {
		n, err := s.CountActiveAdmins(tx)
		if err != nil {
			return err
		}
		if n <= 1 {
			return ErrLastAdmin
		}
	}
	if _, err := tx.Exec(`DELETE FROM users WHERE id=?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// PurgeUsers supprime en lot les comptes volunteer/viewer (jamais les admins).
func (s *Store) PurgeUsers(roles []string) (int64, error) {
	if len(roles) == 0 {
		return 0, nil
	}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(roles)), ",")
	args := make([]any, len(roles))
	for i, r := range roles {
		args[i] = r
	}
	res, err := s.DB.Exec(`DELETE FROM users WHERE role IN (`+ph+`) AND role <> 'admin' AND status='active'`, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// NoLoginDomain : les bénévoles créés par un admin sans compte de connexion
// reçoivent une adresse factice sous ce domaine (réservé, jamais routable).
const NoLoginDomain = "@sans-compte.invalid"

func (s *Store) HasAdmin() (bool, error) {
	var n int
	err := s.DB.QueryRow(`SELECT COUNT(*) FROM users WHERE role='admin'`).Scan(&n)
	return n > 0, err
}

// ---------- Sessions ----------

func (s *Store) CreateSession(tokenHash string, userID int64, expires time.Time) error {
	_, err := s.DB.Exec(`INSERT INTO sessions(token_hash,user_id,expires_at) VALUES (?,?,?)`,
		tokenHash, userID, expires.UTC().Format(TimeLayout))
	return err
}

func (s *Store) UserBySession(tokenHash string) (*User, error) {
	return scanUser(s.DB.QueryRow(`SELECT u.id,u.pseudo,u.email,u.phone,u.password_hash,u.role,u.status,u.created_at
		FROM sessions s JOIN users u ON u.id=s.user_id WHERE s.token_hash=? AND s.expires_at>?`,
		tokenHash, time.Now().UTC().Format(TimeLayout)))
}

func (s *Store) DeleteSession(tokenHash string) error {
	_, err := s.DB.Exec(`DELETE FROM sessions WHERE token_hash=?`, tokenHash)
	return err
}

func (s *Store) PurgeExpiredSessions() error {
	_, err := s.DB.Exec(`DELETE FROM sessions WHERE expires_at<=?`, time.Now().UTC().Format(TimeLayout))
	return err
}

// ---------- Events ----------

func (s *Store) CreateEvent(e *Event) error {
	res, err := s.DB.Exec(`INSERT INTO events(title,date_start,date_end,location,description,is_published) VALUES (?,?,?,?,?,?)`,
		e.Title, e.DateStart, e.DateEnd, e.Location, e.Description, e.IsPublished)
	if err != nil {
		return err
	}
	e.ID, _ = res.LastInsertId()
	return nil
}

func (s *Store) UpdateEvent(e *Event) error {
	res, err := s.DB.Exec(`UPDATE events SET title=?,date_start=?,date_end=?,location=?,description=?,is_published=? WHERE id=?`,
		e.Title, e.DateStart, e.DateEnd, e.Location, e.Description, e.IsPublished, e.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeleteEvent(id int64) error { return s.deleteByID("events", id) }
func (s *Store) DeletePost(id int64) error  { return s.deleteByID("posts", id) }
func (s *Store) DeleteShift(id int64) error { return s.deleteByID("shifts", id) }

func (s *Store) deleteByID(table string, id int64) error {
	res, err := s.DB.Exec(`DELETE FROM `+table+` WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func scanEvent(r interface{ Scan(...any) error }) (*Event, error) {
	var e Event
	if err := r.Scan(&e.ID, &e.Title, &e.DateStart, &e.DateEnd, &e.Location, &e.Description, &e.IsPublished); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &e, nil
}

const eventCols = `id,title,date_start,date_end,location,description,is_published`

func (s *Store) EventByID(id int64) (*Event, error) {
	return scanEvent(s.DB.QueryRow(`SELECT `+eventCols+` FROM events WHERE id=?`, id))
}

func (s *Store) ListEvents(publishedOnly bool) ([]Event, error) {
	q := `SELECT ` + eventCols + ` FROM events`
	if publishedOnly {
		q += ` WHERE is_published=1`
	}
	q += ` ORDER BY date_start, id`
	rows, err := s.DB.Query(q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Event{}
	for rows.Next() {
		e, err := scanEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *e)
	}
	return out, rows.Err()
}

// EventDetail renvoie la soirée avec postes, créneaux et inscrits.
func (s *Store) EventDetail(id int64) (*EventDetail, error) {
	ev, err := s.EventByID(id)
	if err != nil {
		return nil, err
	}
	d := &EventDetail{Event: *ev, Posts: []PostView{}}

	prows, err := s.DB.Query(`SELECT id,event_id,name,description,restricted,staff,max_shift_minutes,cover_start,cover_end FROM posts WHERE event_id=? ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	idx := map[int64]int{}
	for prows.Next() {
		var p PostView
		if err := prows.Scan(&p.ID, &p.EventID, &p.Name, &p.Description, &p.Restricted, &p.Staff, &p.MaxShiftMinutes, &p.CoverStart, &p.CoverEnd); err != nil {
			prows.Close()
			return nil, err
		}
		p.Shifts = []ShiftView{}
		idx[p.ID] = len(d.Posts)
		d.Posts = append(d.Posts, p)
	}
	prows.Close()

	srows, err := s.DB.Query(`SELECT s.id,s.post_id,s.start_time,s.end_time,s.max_volunteers
		FROM shifts s JOIN posts p ON p.id=s.post_id WHERE p.event_id=? ORDER BY s.start_time, s.id`, id)
	if err != nil {
		return nil, err
	}
	type loc struct{ p, s int }
	shiftLoc := map[int64]loc{}
	for srows.Next() {
		var sv ShiftView
		if err := srows.Scan(&sv.ID, &sv.PostID, &sv.StartTime, &sv.EndTime, &sv.MaxVolunteers); err != nil {
			srows.Close()
			return nil, err
		}
		sv.Volunteers = []Volunteer{}
		pi := idx[sv.PostID]
		d.Posts[pi].Shifts = append(d.Posts[pi].Shifts, sv)
		shiftLoc[sv.ID] = loc{pi, len(d.Posts[pi].Shifts) - 1}
	}
	srows.Close()

	arows, err := s.DB.Query(`SELECT a.shift_id,u.id,u.pseudo FROM assignments a
		JOIN shifts s ON s.id=a.shift_id JOIN posts p ON p.id=s.post_id JOIN users u ON u.id=a.user_id
		WHERE p.event_id=? ORDER BY a.id`, id)
	if err != nil {
		return nil, err
	}
	defer arows.Close()
	for arows.Next() {
		var sid int64
		var v Volunteer
		if err := arows.Scan(&sid, &v.UserID, &v.Pseudo); err != nil {
			return nil, err
		}
		l := shiftLoc[sid]
		sh := &d.Posts[l.p].Shifts[l.s]
		sh.Volunteers = append(sh.Volunteers, v)
	}
	return d, arows.Err()
}

// ---------- Posts & Shifts ----------

func (s *Store) CreatePost(p *Post) error {
	res, err := s.DB.Exec(`INSERT INTO posts(event_id,name,description,restricted,staff,max_shift_minutes,cover_start,cover_end) VALUES (?,?,?,?,?,?,?,?)`,
		p.EventID, p.Name, p.Description, p.Restricted, p.Staff, p.MaxShiftMinutes, p.CoverStart, p.CoverEnd)
	if err != nil {
		return err
	}
	p.ID, _ = res.LastInsertId()
	return nil
}

func (s *Store) UpdatePost(p *Post) error {
	res, err := s.DB.Exec(`UPDATE posts SET name=?,description=?,restricted=?,staff=?,max_shift_minutes=?,cover_start=?,cover_end=? WHERE id=?`,
		p.Name, p.Description, p.Restricted, p.Staff, p.MaxShiftMinutes, p.CoverStart, p.CoverEnd, p.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) PostByID(id int64) (*Post, error) {
	var p Post
	err := s.DB.QueryRow(`SELECT id,event_id,name,description,restricted,staff,max_shift_minutes,cover_start,cover_end FROM posts WHERE id=?`, id).Scan(&p.ID, &p.EventID, &p.Name, &p.Description, &p.Restricted, &p.Staff, &p.MaxShiftMinutes, &p.CoverStart, &p.CoverEnd)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &p, err
}

func (s *Store) CreateShift(sh *Shift) error {
	res, err := s.DB.Exec(`INSERT INTO shifts(post_id,start_time,end_time,max_volunteers) VALUES (?,?,?,?)`,
		sh.PostID, sh.StartTime, sh.EndTime, sh.MaxVolunteers)
	if err != nil {
		return err
	}
	sh.ID, _ = res.LastInsertId()
	return nil
}

// UpdateShift modifie horaires et capacité d'un créneau. Refuse une capacité
// inférieure au nombre d'inscrits ou un nouvel horaire qui ferait chevaucher
// un inscrit avec l'un de ses autres créneaux.
func (s *Store) UpdateShift(sh *Shift) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var exists int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM shifts WHERE id=?`, sh.ID).Scan(&exists); err != nil {
		return err
	}
	if exists == 0 {
		return ErrNotFound
	}
	var count int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM assignments WHERE shift_id=?`, sh.ID).Scan(&count); err != nil {
		return err
	}
	if sh.MaxVolunteers < count {
		return ErrShiftFull
	}
	var overlap int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM assignments a
		JOIN assignments b ON b.user_id=a.user_id AND b.shift_id<>a.shift_id
		JOIN shifts s ON s.id=b.shift_id
		WHERE a.shift_id=? AND s.start_time < ? AND s.end_time > ?`, sh.ID, sh.EndTime, sh.StartTime).Scan(&overlap); err != nil {
		return err
	}
	if overlap > 0 {
		return ErrOverlap
	}
	if _, err := tx.Exec(`UPDATE shifts SET start_time=?,end_time=?,max_volunteers=? WHERE id=?`,
		sh.StartTime, sh.EndTime, sh.MaxVolunteers, sh.ID); err != nil {
		return err
	}
	return tx.Commit()
}

// EventIDOfShift renvoie la soirée à laquelle appartient un créneau.
func (s *Store) EventIDOfShift(shiftID int64) (int64, error) {
	var id int64
	err := s.DB.QueryRow(`SELECT p.event_id FROM shifts s JOIN posts p ON p.id=s.post_id WHERE s.id=?`, shiftID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	return id, err
}

func (s *Store) EventIDOfPost(postID int64) (int64, error) {
	p, err := s.PostByID(postID)
	if err != nil {
		return 0, err
	}
	return p.EventID, nil
}

// ---------- Assignments ----------

// Assign inscrit un utilisateur sur un créneau (capacité + chevauchement,
// en transaction).
func (s *Store) Assign(shiftID, userID int64) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var start, end string
	var max int
	if err := tx.QueryRow(`SELECT start_time,end_time,max_volunteers FROM shifts WHERE id=?`, shiftID).Scan(&start, &end, &max); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	var exists int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM assignments WHERE shift_id=? AND user_id=?`, shiftID, userID).Scan(&exists); err != nil {
		return err
	}
	if exists > 0 {
		return ErrAlreadyAssign
	}
	var count int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM assignments WHERE shift_id=?`, shiftID).Scan(&count); err != nil {
		return err
	}
	if count >= max {
		return ErrShiftFull
	}
	var overlap int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM assignments a JOIN shifts s ON s.id=a.shift_id
		WHERE a.user_id=? AND s.start_time < ? AND s.end_time > ?`, userID, end, start).Scan(&overlap); err != nil {
		return err
	}
	if overlap > 0 {
		return ErrOverlap
	}
	if _, err := tx.Exec(`INSERT INTO assignments(shift_id,user_id) VALUES (?,?)`, shiftID, userID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) Unassign(shiftID, userID int64) error {
	res, err := s.DB.Exec(`DELETE FROM assignments WHERE shift_id=? AND user_id=?`, shiftID, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) MyAssignments(userID int64) ([]MyAssignment, error) {
	rows, err := s.DB.Query(`SELECT a.id,s.id,s.start_time,s.end_time,p.name,e.id,e.title,e.location
		FROM assignments a JOIN shifts s ON s.id=a.shift_id JOIN posts p ON p.id=s.post_id JOIN events e ON e.id=p.event_id
		WHERE a.user_id=? ORDER BY s.start_time, s.id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MyAssignment{}
	for rows.Next() {
		var m MyAssignment
		if err := rows.Scan(&m.AssignmentID, &m.ShiftID, &m.StartTime, &m.EndTime, &m.PostName, &m.EventID, &m.EventTitle, &m.Location); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// ---------- Préférences & génération automatique ----------

type TimeRange struct {
	StartTime string `json:"start_time"`
	EndTime   string `json:"end_time"`
}

// Preferences : choix d'un bénévole pour une soirée.
type Preferences struct {
	PostIDs          []int64     `json:"post_ids"`
	Unavailabilities []TimeRange `json:"unavailabilities"`
}

func (s *Store) GetPreferences(eventID, userID int64) (*Preferences, error) {
	p := &Preferences{PostIDs: []int64{}, Unavailabilities: []TimeRange{}}
	rows, err := s.DB.Query(`SELECT post_id FROM post_preferences WHERE event_id=? AND user_id=? ORDER BY post_id`, eventID, userID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		p.PostIDs = append(p.PostIDs, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	urows, err := s.DB.Query(`SELECT start_time,end_time FROM unavailabilities WHERE event_id=? AND user_id=? ORDER BY start_time, id`, eventID, userID)
	if err != nil {
		return nil, err
	}
	defer urows.Close()
	for urows.Next() {
		var r TimeRange
		if err := urows.Scan(&r.StartTime, &r.EndTime); err != nil {
			return nil, err
		}
		p.Unavailabilities = append(p.Unavailabilities, r)
	}
	return p, urows.Err()
}

// SetPreferences remplace les préférences d'un bénévole pour une soirée.
// Les postes doivent appartenir à la soirée.
func (s *Store) SetPreferences(eventID, userID int64, p *Preferences) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM post_preferences WHERE event_id=? AND user_id=?`, eventID, userID); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM unavailabilities WHERE event_id=? AND user_id=?`, eventID, userID); err != nil {
		return err
	}
	for _, pid := range p.PostIDs {
		var n int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM posts WHERE id=? AND event_id=?`, pid, eventID).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		if _, err := tx.Exec(`INSERT OR IGNORE INTO post_preferences(event_id,user_id,post_id) VALUES (?,?,?)`, eventID, userID, pid); err != nil {
			return err
		}
	}
	for _, r := range p.Unavailabilities {
		if _, err := tx.Exec(`INSERT INTO unavailabilities(event_id,user_id,start_time,end_time) VALUES (?,?,?,?)`,
			eventID, userID, r.StartTime, r.EndTime); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// AllPreferences renvoie les préférences de tous les bénévoles d'une soirée, par utilisateur.
func (s *Store) AllPreferences(eventID int64) (map[int64]*Preferences, error) {
	out := map[int64]*Preferences{}
	get := func(uid int64) *Preferences {
		if out[uid] == nil {
			out[uid] = &Preferences{PostIDs: []int64{}, Unavailabilities: []TimeRange{}}
		}
		return out[uid]
	}
	rows, err := s.DB.Query(`SELECT user_id,post_id FROM post_preferences WHERE event_id=?`, eventID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var uid, pid int64
		if err := rows.Scan(&uid, &pid); err != nil {
			rows.Close()
			return nil, err
		}
		get(uid).PostIDs = append(get(uid).PostIDs, pid)
	}
	rows.Close()
	urows, err := s.DB.Query(`SELECT user_id,start_time,end_time FROM unavailabilities WHERE event_id=?`, eventID)
	if err != nil {
		return nil, err
	}
	defer urows.Close()
	for urows.Next() {
		var uid int64
		var r TimeRange
		if err := urows.Scan(&uid, &r.StartTime, &r.EndTime); err != nil {
			return nil, err
		}
		get(uid).Unavailabilities = append(get(uid).Unavailabilities, r)
	}
	return out, urows.Err()
}

// ClearEventAssignments supprime toutes les inscriptions d'une soirée.
func (s *Store) ClearEventAssignments(eventID int64) error {
	_, err := s.DB.Exec(`DELETE FROM assignments WHERE shift_id IN (
		SELECT s.id FROM shifts s JOIN posts p ON p.id=s.post_id WHERE p.event_id=?)`, eventID)
	return err
}

// CreateShifts insère plusieurs créneaux en une seule transaction.
func (s *Store) CreateShifts(shifts []Shift) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, sh := range shifts {
		if _, err := tx.Exec(`INSERT INTO shifts(post_id,start_time,end_time,max_volunteers) VALUES (?,?,?,?)`,
			sh.PostID, sh.StartTime, sh.EndTime, sh.MaxVolunteers); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DeleteAutoShifts supprime les créneaux (et leurs inscriptions) des postes
// de la soirée réglés pour la génération automatique (staff > 0).
func (s *Store) DeleteAutoShifts(eventID int64) error {
	_, err := s.DB.Exec(`DELETE FROM shifts WHERE post_id IN (SELECT id FROM posts WHERE event_id=? AND staff>0)`, eventID)
	return err
}
