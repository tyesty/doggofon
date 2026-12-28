package store

import "strings"

// Label is a word people gave to events, with how often it is used.
type Label struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// NameSession gives a session a name; an empty one removes it.
func (s *Store) NameSession(id int64, name string) error {
	return affected(s.db.Exec(`UPDATE sessions SET name=? WHERE id=?`, name, id))
}

// SetLabels replaces the labels of an event and returns them as stored: a label that exists
// already keeps its spelling, so "briefträger" does not become a second one.
func (s *Store) SetLabels(event int64, names []string) ([]string, error) {
	known, err := s.Labels()
	if err != nil {
		return nil, err
	}
	out := []string{}
	add := func(name string) {
		for _, k := range known {
			if strings.EqualFold(k.Name, name) {
				name = k.Name
				break
			}
		}
		for _, o := range out {
			if strings.EqualFold(o, name) {
				return
			}
		}
		out = append(out, name)
	}
	for _, n := range names {
		add(n)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRow(`SELECT count(*) FROM events WHERE id=?`, event).Scan(&n); err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, ErrNotFound
	}
	if _, err := tx.Exec(`DELETE FROM event_labels WHERE event=?`, event); err != nil {
		return nil, err
	}
	for _, name := range out {
		if _, err := tx.Exec(`INSERT INTO event_labels (event, name) VALUES (?,?)`, event, name); err != nil {
			return nil, err
		}
	}
	return out, tx.Commit()
}

// Labels lists all labels, the most used first.
func (s *Store) Labels() ([]Label, error) {
	rows, err := s.db.Query(`SELECT name, count(*) AS n FROM event_labels GROUP BY name ORDER BY n DESC, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Label{}
	for rows.Next() {
		var l Label
		if err := rows.Scan(&l.Name, &l.Count); err != nil {
			return nil, err
		}
		list = append(list, l)
	}
	return list, rows.Err()
}

// AllEvents lists the events of all sessions, newest first.
func (s *Store) AllEvents() ([]Event, error) {
	return s.events(`ORDER BY start DESC, id DESC`)
}

// Event returns one event.
func (s *Store) Event(id int64) (Event, error) {
	list, err := s.events(`WHERE id=?`, id)
	if err == nil && len(list) == 0 {
		err = ErrNotFound
	}
	if err != nil {
		return Event{}, err
	}
	return list[0], nil
}
