// Package store keeps cameras, sessions and episodes in SQLite.
package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// ErrNotFound is returned when a row does not exist.
var ErrNotFound = errors.New("not found")

// Camera is one source.
type Camera struct {
	ID, Name, Kind string
	// Config is what the driver of this kind needs; it may hold passwords.
	Config map[string]string
}

// Session is one time alone. End is zero while it runs; Seen is the last sign of life.
type Session struct {
	ID               int64
	Start, End, Seen time.Time
	// Name is what people call it, for example "Concert"; often empty.
	Name string
	// Target is how long a training is meant to last; zero is no training.
	Target time.Duration
	// Archived sessions are left out of the history, but still count and can be found.
	Archived bool
}

// Event is a stored episode.
type Event struct {
	ID, SessionID int64
	CameraID      string
	Kind          string
	Start, End    time.Time
	Hits          int
	Peak          float64
	Clip          bool
	// Labels are the words people gave it, for example "Postman".
	Labels []string
	// Dog is set when the dog itself was recognised in the picture.
	Dog bool
	// Seen counts the looks at the picture during the event that showed the dog.
	Seen int
	// Before are the noises shortly before a sound of the dog.
	Before []Cue
}

// Cue is something that was noticed shortly before the dog made a sound.
type Cue struct {
	Kind string `json:"kind"`
	// Seconds is how long before.
	Seconds int `json:"seconds"`
}

// Sample is the loudest and liveliest moment of a short stretch, for the curves.
type Sample struct {
	CameraID string
	At       time.Time
	Level    float64
	Motion   float64
}

// Store wraps the database.
type Store struct{ db *sql.DB }

const schema = `
CREATE TABLE IF NOT EXISTS cameras (id TEXT PRIMARY KEY, name TEXT NOT NULL, kind TEXT NOT NULL, url TEXT NOT NULL, created INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS sessions (id INTEGER PRIMARY KEY AUTOINCREMENT, start INTEGER NOT NULL, stop INTEGER NOT NULL DEFAULT 0, seen INTEGER NOT NULL, name TEXT NOT NULL DEFAULT '');
CREATE TABLE IF NOT EXISTS events (id INTEGER PRIMARY KEY AUTOINCREMENT, session INTEGER NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
  camera TEXT NOT NULL, kind TEXT NOT NULL, start INTEGER NOT NULL, stop INTEGER NOT NULL, hits INTEGER NOT NULL, peak REAL NOT NULL, clip INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS voices (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, ms INTEGER NOT NULL, created INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS events_session ON events(session, start);
CREATE TABLE IF NOT EXISTS event_labels (event INTEGER NOT NULL REFERENCES events(id) ON DELETE CASCADE, name TEXT NOT NULL, UNIQUE (event, name));
CREATE TABLE IF NOT EXISTS samples (session INTEGER NOT NULL REFERENCES sessions(id) ON DELETE CASCADE, camera TEXT NOT NULL, at INTEGER NOT NULL, level REAL NOT NULL, motion REAL NOT NULL);
CREATE INDEX IF NOT EXISTS samples_session ON samples(session, at);
CREATE TABLE IF NOT EXISTS session_cameras (session INTEGER NOT NULL REFERENCES sessions(id) ON DELETE CASCADE, camera TEXT NOT NULL, name TEXT NOT NULL, PRIMARY KEY (session, camera));
CREATE TABLE IF NOT EXISTS signins (hash TEXT PRIMARY KEY, user BLOB NOT NULL, expires INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS devices (token TEXT PRIMARY KEY, sandbox INTEGER NOT NULL, signin TEXT NOT NULL REFERENCES signins(hash) ON DELETE CASCADE,
  kind TEXT NOT NULL DEFAULT '', lang TEXT NOT NULL DEFAULT '');
CREATE TABLE IF NOT EXISTS settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS reactions (kind TEXT PRIMARY KEY, reaction TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS tokens (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, hash TEXT NOT NULL UNIQUE, owner TEXT NOT NULL, created INTEGER NOT NULL, used INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS accounts (id TEXT PRIMARY KEY, name TEXT NOT NULL, key TEXT NOT NULL UNIQUE, admin INTEGER NOT NULL, password TEXT NOT NULL,
  passkeys BLOB NOT NULL, created INTEGER NOT NULL, invite TEXT NOT NULL, until INTEGER NOT NULL);
`

// Open opens or creates the database file.
func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, err
	}
	if err := upgrade(db); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db}, nil
}

// upgrade adds the columns that older databases lack.
func upgrade(db *sql.DB) error {
	const word, number = "TEXT NOT NULL DEFAULT ''", "INTEGER NOT NULL DEFAULT 0"
	for _, c := range [][3]string{{"devices", "kind", word}, {"devices", "lang", word}, {"sessions", "name", word},
		{"sessions", "target", number}, {"sessions", "archived", number}, {"events", "dog", number}, {"events", "seen", number}, {"events", "before", word}, {"session_cameras", "kind", word}, {"cameras", "config", word}, {"tokens", "account", word}} {
		var n int
		if err := db.QueryRow(`SELECT count(*) FROM pragma_table_info(?) WHERE name=?`, c[0], c[1]).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			if _, err := db.Exec(`ALTER TABLE ` + c[0] + ` ADD COLUMN ` + c[1] + ` ` + c[2]); err != nil {
				return err
			}
		}
	}
	// Tokens from before the column only have a name.
	if _, err := db.Exec(`UPDATE tokens SET account=(SELECT id FROM accounts WHERE name=owner) WHERE account='' AND owner IN (SELECT name FROM accounts)`); err != nil {
		return err
	}
	// Sessions from before the column, as far as the cameras still exist.
	_, err := db.Exec(`UPDATE session_cameras SET kind=(SELECT kind FROM cameras WHERE id=camera) WHERE kind='' AND camera IN (SELECT id FROM cameras)`)
	return err
}

// Setting returns a setting, "" when it was never set.
func (s *Store) Setting(key string) (string, error) {
	var v string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key=?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

// SetSetting stores a setting.
func (s *Store) SetSetting(key, value string) error {
	_, err := s.db.Exec(`INSERT INTO settings VALUES (?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}

// Reactions returns what was chosen per kind.
func (s *Store) Reactions() (map[string]string, error) {
	rows, err := s.db.Query(`SELECT kind, reaction FROM reactions`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		m[k] = v
	}
	return m, rows.Err()
}

// ForgetReaction removes a choice.
func (s *Store) ForgetReaction(kind string) error {
	_, err := s.db.Exec(`DELETE FROM reactions WHERE kind=?`, kind)
	return err
}

// SetReaction stores a choice.
func (s *Store) SetReaction(kind, reaction string) error {
	_, err := s.db.Exec(`INSERT INTO reactions VALUES (?,?) ON CONFLICT(kind) DO UPDATE SET reaction=excluded.reaction`, kind, reaction)
	return err
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

func ms(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func at(v int64) time.Time {
	if v == 0 {
		return time.Time{}
	}
	return time.UnixMilli(v)
}

// NewID returns a random id that is safe in URLs and stream names.
func NewID(prefix string) string {
	b := make([]byte, 6)
	rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

// Cameras lists all cameras in the order they were added.
func (s *Store) Cameras() ([]Camera, error) {
	rows, err := s.db.Query(`SELECT id, name, kind, url, config FROM cameras ORDER BY created, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Camera
	for rows.Next() {
		var c Camera
		var address, config string
		if err := rows.Scan(&c.ID, &c.Name, &c.Kind, &address, &config); err != nil {
			return nil, err
		}
		if config == "" { // from before there were drivers
			c.Config = map[string]string{"url": address}
		} else if err := json.Unmarshal([]byte(config), &c.Config); err != nil {
			return nil, fmt.Errorf("camera %s: %w", c.ID, err)
		}
		list = append(list, c)
	}
	return list, rows.Err()
}

// AddCamera stores a new camera.
func (s *Store) AddCamera(c Camera) error {
	config, err := json.Marshal(c.Config)
	if err != nil {
		return err
	}
	// The address is also kept where an older Doggofon looks for it.
	_, err = s.db.Exec(`INSERT INTO cameras (id, name, kind, url, created, config) VALUES (?,?,?,?,?,?)`, c.ID, c.Name, c.Kind, c.Config["url"], time.Now().UnixMilli(), string(config))
	return err
}

// RenameCamera gives a camera another name, also in the session that runs (0 for none). Earlier
// sessions keep the name it had then, because it may have stood somewhere else.
func (s *Store) RenameCamera(id, name string, session int64) error {
	if err := affected(s.db.Exec(`UPDATE cameras SET name=? WHERE id=?`, name, id)); err != nil {
		return err
	}
	_, err := s.db.Exec(`UPDATE session_cameras SET name=? WHERE camera=? AND session=?`, name, id, session)
	return err
}

// DeleteCamera removes a camera; old sessions keep its name.
func (s *Store) SetCameraConfig(id string, c map[string]string) error {
	config, err := json.Marshal(c)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`UPDATE cameras SET config=? WHERE id=?`, string(config), id)
	return err
}

func (s *Store) DeleteCamera(id string) error {
	return affected(s.db.Exec(`DELETE FROM cameras WHERE id=?`, id))
}

// StartSession begins a session.
func (s *Store) StartSession(now time.Time, target time.Duration) (Session, error) {
	r, err := s.db.Exec(`INSERT INTO sessions (start, seen, target) VALUES (?,?,?)`, ms(now), ms(now), target.Milliseconds())
	if err != nil {
		return Session{}, err
	}
	id, err := r.LastInsertId()
	return Session{ID: id, Start: now, Seen: now, Target: target}, err
}

// SessionCamera remembers that a camera took part, with its name at that time.
func (s *Store) SessionCamera(session int64, c Camera) error {
	_, err := s.db.Exec(`INSERT OR IGNORE INTO session_cameras(session, camera, name, kind) VALUES (?,?,?,?)`, session, c.ID, c.Name, c.Kind)
	return err
}

// SessionCameras returns id → name.
func (s *Store) SessionCameras(session int64) (map[string]string, error) {
	list, err := s.SessionCameraList(session)
	if err != nil {
		return nil, err
	}
	m := map[string]string{}
	for _, c := range list {
		m[c.ID] = c.Name
	}
	return m, nil
}

// SessionCameraList returns the cameras that took part, as they were at that time. Config is not kept.
func (s *Store) SessionCameraList(session int64) ([]Camera, error) {
	rows, err := s.db.Query(`SELECT camera, name, kind FROM session_cameras WHERE session=?`, session)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Camera
	for rows.Next() {
		var c Camera
		if err := rows.Scan(&c.ID, &c.Name, &c.Kind); err != nil {
			return nil, err
		}
		list = append(list, c)
	}
	return list, rows.Err()
}

// Beat records that the session is still being watched.
func (s *Store) Beat(session int64, now time.Time) error {
	_, err := s.db.Exec(`UPDATE sessions SET seen=? WHERE id=?`, ms(now), session)
	return err
}

// EndSession closes a session.
func (s *Store) EndSession(session int64, now time.Time) error {
	_, err := s.db.Exec(`UPDATE sessions SET stop=?, seen=? WHERE id=?`, ms(now), ms(now), session)
	return err
}

// Sessions lists sessions, newest first; a negative limit means all.
func (s *Store) Sessions(limit int) ([]Session, error) {
	return s.sessions(`SELECT id, start, stop, seen, name, target, archived FROM sessions ORDER BY start DESC LIMIT ?`, limit)
}

// SessionsIn lists the sessions in the history or in the archive, newest first.
func (s *Store) SessionsIn(archive bool) ([]Session, error) {
	return s.sessions(`SELECT id, start, stop, seen, name, target, archived FROM sessions WHERE archived=? ORDER BY start DESC`, archive)
}

// ArchiveSession moves a session into the archive or back into the history.
func (s *Store) ArchiveSession(id int64, archive bool) error {
	_, err := s.db.Exec(`UPDATE sessions SET archived=? WHERE id=?`, archive, id)
	return err
}

// Session returns one session.
func (s *Store) Session(id int64) (Session, error) {
	list, err := s.sessions(`SELECT id, start, stop, seen, name, target, archived FROM sessions WHERE id=?`, id)
	if err == nil && len(list) == 0 {
		err = ErrNotFound
	}
	if err != nil {
		return Session{}, err
	}
	return list[0], nil
}

// Running returns the open session, or ErrNotFound.
func (s *Store) Running() (Session, error) {
	list, err := s.sessions(`SELECT id, start, stop, seen, name, target, archived FROM sessions WHERE stop=0 ORDER BY start DESC LIMIT ?`, 1)
	if err == nil && len(list) == 0 {
		err = ErrNotFound
	}
	if err != nil {
		return Session{}, err
	}
	return list[0], nil
}

func (s *Store) sessions(q string, arg any) ([]Session, error) {
	rows, err := s.db.Query(q, arg)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Session
	for rows.Next() {
		var v Session
		var a, b, c, target int64
		if err := rows.Scan(&v.ID, &a, &b, &c, &v.Name, &target, &v.Archived); err != nil {
			return nil, err
		}
		v.Start, v.End, v.Seen, v.Target = at(a), at(b), at(c), time.Duration(target)*time.Millisecond
		list = append(list, v)
	}
	return list, rows.Err()
}

// DeleteSession removes a session with everything in it.
func (s *Store) DeleteSession(id int64) error {
	return affected(s.db.Exec(`DELETE FROM sessions WHERE id=?`, id))
}

// DeleteSessions removes all sessions with everything in them, also from the file.
func (s *Store) DeleteSessions() error {
	for _, q := range []string{`DELETE FROM sessions`, `VACUUM`, `PRAGMA wal_checkpoint(TRUNCATE)`} {
		if _, err := s.db.Exec(q); err != nil {
			return err
		}
	}
	return nil
}

// AddEvent stores a new event and returns its id.
func (s *Store) AddEvent(e Event) (int64, error) {
	before := ""
	if len(e.Before) > 0 {
		raw, err := json.Marshal(e.Before)
		if err != nil {
			return 0, err
		}
		before = string(raw)
	}
	r, err := s.db.Exec(`INSERT INTO events (session, camera, kind, start, stop, hits, peak, dog, seen, before) VALUES (?,?,?,?,?,?,?,?,?,?)`,
		e.SessionID, e.CameraID, e.Kind, ms(e.Start), ms(e.End), e.Hits, e.Peak, e.Dog, e.Seen, before)
	if err != nil {
		return 0, err
	}
	return r.LastInsertId()
}

// UpdateEvent stores the progress of an event.
func (s *Store) UpdateEvent(e Event) error {
	_, err := s.db.Exec(`UPDATE events SET kind=?, stop=?, hits=?, peak=?, dog=?, seen=? WHERE id=?`, e.Kind, ms(e.End), e.Hits, e.Peak, e.Dog, e.Seen, e.ID)
	return err
}

// SetClip marks that a clip exists.
func (s *Store) SetClip(id int64) error {
	return affected(s.db.Exec(`UPDATE events SET clip=1 WHERE id=?`, id))
}

// Events lists the events of a session in order.
func (s *Store) Events(session int64) ([]Event, error) {
	return s.events(`WHERE session=? ORDER BY start, id`, session)
}

// between separates labels in a query; it cannot be typed into one.
const between = "\x1f"

func (s *Store) events(where string, args ...any) ([]Event, error) {
	rows, err := s.db.Query(`SELECT id, session, camera, kind, start, stop, hits, peak, clip, dog, seen, before,
		(SELECT coalesce(group_concat(name, char(31)), '') FROM (SELECT name FROM event_labels WHERE event=events.id ORDER BY rowid)) FROM events `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Event
	for rows.Next() {
		var e Event
		var a, b int64
		var labels, before string
		if err := rows.Scan(&e.ID, &e.SessionID, &e.CameraID, &e.Kind, &a, &b, &e.Hits, &e.Peak, &e.Clip, &e.Dog, &e.Seen, &before, &labels); err != nil {
			return nil, err
		}
		e.Start, e.End = at(a), at(b)
		if before != "" {
			if err := json.Unmarshal([]byte(before), &e.Before); err != nil {
				return nil, err
			}
		}
		if labels != "" {
			e.Labels = strings.Split(labels, between)
		}
		list = append(list, e)
	}
	return list, rows.Err()
}

// AddSample stores one point of the curves.
func (s *Store) AddSample(session int64, v Sample) error {
	_, err := s.db.Exec(`INSERT INTO samples VALUES (?,?,?,?,?)`, session, v.CameraID, ms(v.At), v.Level, v.Motion)
	return err
}

// Samples lists the curve points of a session in order.
func (s *Store) Samples(session int64) ([]Sample, error) {
	rows, err := s.db.Query(`SELECT camera, at, level, motion FROM samples WHERE session=? ORDER BY at`, session)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Sample
	for rows.Next() {
		var v Sample
		var a int64
		if err := rows.Scan(&v.CameraID, &a, &v.Level, &v.Motion); err != nil {
			return nil, err
		}
		v.At = at(a)
		list = append(list, v)
	}
	return list, rows.Err()
}

// ExpiredClips lists the events with a clip in sessions that ended before the given time. What
// people labelled is worth keeping and not among them.
func (s *Store) ExpiredClips(before time.Time) ([]Event, error) {
	return s.events(`WHERE clip=1 AND session IN (SELECT id FROM sessions WHERE stop>0 AND stop<?)
		AND NOT EXISTS (SELECT 1 FROM event_labels WHERE event=events.id)`, ms(before))
}

// ForgetClip marks that the clip of an event is gone.
func (s *Store) ForgetClip(event int64) error {
	_, err := s.db.Exec(`UPDATE events SET clip=0 WHERE id=?`, event)
	return err
}

// Voice is a recording that can be played to the dog.
type Voice struct {
	ID   int64
	Name string
	// Length is how long it plays.
	Length time.Duration
}

// Voices lists the recordings in the order they were made.
func (s *Store) Voices() ([]Voice, error) {
	rows, err := s.db.Query(`SELECT id, name, ms FROM voices ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Voice
	for rows.Next() {
		var v Voice
		var n int64
		if err := rows.Scan(&v.ID, &v.Name, &n); err != nil {
			return nil, err
		}
		v.Length = time.Duration(n) * time.Millisecond
		list = append(list, v)
	}
	return list, rows.Err()
}

// AddVoice stores a recording and returns its id.
func (s *Store) AddVoice(name string, length time.Duration) (int64, error) {
	r, err := s.db.Exec(`INSERT INTO voices (name, ms, created) VALUES (?,?,?)`, name, length.Milliseconds(), time.Now().UnixMilli())
	if err != nil {
		return 0, err
	}
	return r.LastInsertId()
}

// DeleteVoice forgets a recording.
func (s *Store) DeleteVoice(id int64) error {
	return affected(s.db.Exec(`DELETE FROM voices WHERE id=?`, id))
}

// Signins keeps sign-ins for the auth package.
type Signins struct{ *Store }

// CreateSession stores a sign-in and drops expired ones.
func (s Signins) CreateSession(hash string, user []byte, expires time.Time) error {
	if _, err := s.db.Exec(`DELETE FROM signins WHERE expires<?`, time.Now().UnixMilli()); err != nil {
		return err
	}
	_, err := s.db.Exec(`INSERT INTO signins VALUES (?,?,?)`, hash, user, ms(expires))
	return err
}

// Session returns the user of a sign-in, or nil.
func (s Signins) Session(hash string) ([]byte, time.Time, error) {
	var user []byte
	var expires int64
	err := s.db.QueryRow(`SELECT user, expires FROM signins WHERE hash=?`, hash).Scan(&user, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, time.Time{}, nil
	}
	return user, at(expires), err
}

// DeleteSession ends a sign-in and with it its devices.
func (s Signins) DeleteSession(hash string) error {
	_, err := s.db.Exec(`DELETE FROM signins WHERE hash=?`, hash)
	return err
}

// Device is an iPhone that wants notifications.
type Device struct {
	Token   string
	Sandbox bool
	// Kind is empty for notifications, "activity" for starting a Live Activity and
	// "activity:<session>" for the one that follows this session.
	Kind string
	// Lang is the language of the phone.
	Lang string
	// Signin is the hash of the sign-in it belongs to.
	Signin string
	// Owner tells whose device it is.
	Owner string
	// Admin tells whether it belongs to somebody who looks after Doggofon.
	Admin bool
}

// SetDevice registers a device for a sign-in.
func (s *Store) SetDevice(d Device, signin string) error {
	// Every sign-in is one device. An older token of it, for example from before the app was
	// installed again, would deliver everything twice.
	if _, err := s.db.Exec(`DELETE FROM devices WHERE signin=? AND kind=? AND token<>?`, signin, d.Kind, d.Token); err != nil {
		return err
	}
	_, err := s.db.Exec(`INSERT INTO devices (token, sandbox, signin, kind, lang) VALUES (?,?,?,?,?)
		ON CONFLICT(token) DO UPDATE SET sandbox=excluded.sandbox, signin=excluded.signin, kind=excluded.kind, lang=excluded.lang`, d.Token, d.Sandbox, signin, d.Kind, d.Lang)
	return err
}

// DeleteDevice forgets a device.
func (s *Store) DeleteDevice(token string) error {
	_, err := s.db.Exec(`DELETE FROM devices WHERE token=?`, token)
	return err
}

// ForgetKind removes all tokens of a kind.
func (s *Store) ForgetKind(kind string) error {
	_, err := s.db.Exec(`DELETE FROM devices WHERE kind=?`, kind)
	return err
}

// Devices lists the tokens of one kind of everyone whose sign-in is still valid.
func (s *Store) Devices(kind string) ([]Device, error) {
	rows, err := s.db.Query(`SELECT d.token, d.sandbox, d.kind, d.lang, d.signin, CASE WHEN json_valid(CAST(s.user AS TEXT)) THEN COALESCE(json_extract(CAST(s.user AS TEXT), '$.subject'), '') ELSE '' END,
		CASE WHEN json_valid(CAST(s.user AS TEXT)) THEN COALESCE(json_extract(CAST(s.user AS TEXT), '$.admin'), 0) ELSE 0 END FROM devices d JOIN signins s ON s.hash=d.signin WHERE s.expires>? AND d.kind=?`, time.Now().UnixMilli(), kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Device
	for rows.Next() {
		var d Device
		if err := rows.Scan(&d.Token, &d.Sandbox, &d.Kind, &d.Lang, &d.Signin, &d.Owner, &d.Admin); err != nil {
			return nil, err
		}
		list = append(list, d)
	}
	return list, rows.Err()
}

// Token lets an assistant use the MCP server and nothing else.
type Token struct {
	ID      int64     `json:"id"`
	Name    string    `json:"name"`
	Owner   string    `json:"owner"`
	Created time.Time `json:"created"`
	Used    time.Time `json:"used,omitzero"`
}

// AddToken stores a token by its hash. The owner is a name to show, the account is whose it is.
func (s *Store) AddToken(name, hash, owner, account string) error {
	_, err := s.db.Exec(`INSERT INTO tokens (name, hash, owner, account, created) VALUES (?,?,?,?,?)`, name, hash, owner, account, time.Now().UnixMilli())
	return err
}

// Tokens lists all tokens.
func (s *Store) Tokens() ([]Token, error) {
	rows, err := s.db.Query(`SELECT id, name, owner, created, used FROM tokens ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Token{}
	for rows.Next() {
		var t Token
		var created, used int64
		if err := rows.Scan(&t.ID, &t.Name, &t.Owner, &created, &used); err != nil {
			return nil, err
		}
		t.Created, t.Used = at(created), at(used)
		list = append(list, t)
	}
	return list, rows.Err()
}

// UseToken reports whether a token exists and notes its use.
func (s *Store) UseToken(hash string) (bool, error) {
	res, err := s.db.Exec(`UPDATE tokens SET used=? WHERE hash=?`, time.Now().UnixMilli(), hash)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// DeleteToken revokes a token.
func (s *Store) DeleteToken(id int64) error {
	_, err := s.db.Exec(`DELETE FROM tokens WHERE id=?`, id)
	return err
}

func affected(r sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
