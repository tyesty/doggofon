package store

import (
	"database/sql"
	"errors"
	"strings"
	"time"
)

// ErrNameTaken says that somebody else already has this name.
var ErrNameTaken = errors.New("name taken")

// Account is a person that Doggofon signs in itself. Until the invitation is
// accepted it has neither passkeys nor a password.
type Account struct {
	ID    string
	Name  string
	Admin bool
	// Password is the encoded hash, "" for none.
	Password string
	// Passkeys is a JSON list that belongs to the auth package.
	Passkeys []byte
	Created  time.Time
	// Invite is the hash of the open link, "" for none.
	Invite string
	Until  time.Time
}

const accountColumns = `id, name, admin, password, passkeys, created, invite, until`

func scanAccount(row interface{ Scan(...any) error }) (*Account, error) {
	var a Account
	var created, until int64
	err := row.Scan(&a.ID, &a.Name, &a.Admin, &a.Password, &a.Passkeys, &created, &a.Invite, &until)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	a.Created, a.Until = at(created), at(until)
	return &a, nil
}

// nameKey makes names equal that people take for the same.
func nameKey(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

// Accounts lists everybody, the oldest first.
func (s *Store) Accounts() ([]Account, error) {
	rows, err := s.db.Query(`SELECT ` + accountColumns + ` FROM accounts ORDER BY created, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Account
	for rows.Next() {
		a, err := scanAccount(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, *a)
	}
	return list, rows.Err()
}

// Account returns the account with this id.
func (s *Store) Account(id string) (*Account, error) {
	return scanAccount(s.db.QueryRow(`SELECT `+accountColumns+` FROM accounts WHERE id=?`, id))
}

// AccountNamed returns the account with this name.
func (s *Store) AccountNamed(name string) (*Account, error) {
	return scanAccount(s.db.QueryRow(`SELECT `+accountColumns+` FROM accounts WHERE key=?`, nameKey(name)))
}

// AccountInvited returns the account that an open link belongs to.
func (s *Store) AccountInvited(hash string) (*Account, error) {
	if hash == "" {
		return nil, ErrNotFound
	}
	return scanAccount(s.db.QueryRow(`SELECT `+accountColumns+` FROM accounts WHERE invite=? AND until>?`, hash, time.Now().UnixMilli()))
}

// SaveAccount creates or changes an account.
func (s *Store) SaveAccount(a Account) error {
	var other string
	err := s.db.QueryRow(`SELECT id FROM accounts WHERE key=? AND id<>?`, nameKey(a.Name), a.ID).Scan(&other)
	if err == nil {
		return ErrNameTaken
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if a.Passkeys == nil {
		a.Passkeys = []byte("[]")
	}
	_, err = s.db.Exec(`INSERT INTO accounts (id, name, key, admin, password, passkeys, created, invite, until) VALUES (?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET name=excluded.name, key=excluded.key, admin=excluded.admin, password=excluded.password,
		passkeys=excluded.passkeys, invite=excluded.invite, until=excluded.until`,
		a.ID, a.Name, nameKey(a.Name), a.Admin, a.Password, a.Passkeys, ms(a.Created), a.Invite, ms(a.Until))
	return err
}

// DeleteAccount removes a person with their sign-ins, devices and assistants.
func (s *Store) DeleteAccount(id string) error {
	if _, err := s.EndSignins(id, ""); err != nil {
		return err
	}
	if err := s.EndTokens(id); err != nil {
		return err
	}
	return affected(s.db.Exec(`DELETE FROM accounts WHERE id=?`, id))
}

// EndSignins signs an account out everywhere, except for the sign-in with the hash keep,
// and tells how many ended.
func (s *Store) EndSignins(id, keep string) (int64, error) {
	res, err := s.db.Exec(`DELETE FROM signins WHERE json_extract(CAST(user AS TEXT), '$.account')=? AND hash<>?`, id, keep)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// EndEverything signs everybody out and removes all assistants.
func (s *Store) EndEverything() error {
	_, err := s.db.Exec(`DELETE FROM signins; DELETE FROM tokens`)
	return err
}

// EndTokens removes the assistants of an account.
func (s *Store) EndTokens(account string) error {
	_, err := s.db.Exec(`DELETE FROM tokens WHERE account=?`, account)
	return err
}
