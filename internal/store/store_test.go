package store

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

func TestAnOlderDatabaseIsUpgraded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "doggofon.db")
	old, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(`CREATE TABLE signins (hash TEXT PRIMARY KEY, user BLOB NOT NULL, expires INTEGER NOT NULL);
		CREATE TABLE devices (token TEXT PRIMARY KEY, sandbox INTEGER NOT NULL, signin TEXT NOT NULL REFERENCES signins(hash) ON DELETE CASCADE);
		CREATE TABLE sessions (id INTEGER PRIMARY KEY AUTOINCREMENT, start INTEGER NOT NULL, stop INTEGER NOT NULL DEFAULT 0, seen INTEGER NOT NULL);
		INSERT INTO sessions VALUES (1, 5, 6, 6);
		INSERT INTO signins VALUES ('s', '{}', ?); INSERT INTO devices VALUES ('t', 1, 's')`, time.Now().Add(time.Hour).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	old.Close()
	for range 2 {
		db, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		if list, err := db.Devices(""); err != nil || len(list) != 1 || !list[0].Sandbox {
			t.Errorf("%v %v", list, err)
		}
		if err := db.NameSession(1, "Concert"); err != nil {
			t.Error(err)
		}
		if v, err := db.Session(1); err != nil || v.Name != "Concert" || v.End.UnixMilli() != 6 {
			t.Errorf("%v %v", v, err)
		}
		if err := db.SetDevice(Device{Token: "a", Kind: "activity:3", Lang: "de"}, "s"); err != nil {
			t.Error(err)
		}
		if list, _ := db.Devices("activity:3"); len(list) != 1 || list[0].Lang != "de" {
			t.Errorf("%v", list)
		}
		db.Close()
	}
}

func TestCamerasFromBeforeDriversKeepTheirAddress(t *testing.T) {
	path := filepath.Join(t.TempDir(), "doggofon.db")
	old, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(`CREATE TABLE cameras (id TEXT PRIMARY KEY, name TEXT NOT NULL, kind TEXT NOT NULL, url TEXT NOT NULL, created INTEGER NOT NULL);
		INSERT INTO cameras VALUES ('a', 'Hall', 'rtsp', 'rtsp://u:p@cam/s', 1)`); err != nil {
		t.Fatal(err)
	}
	old.Close()
	for range 2 { // the second start finds the new column
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		list, err := s.Cameras()
		if err != nil || len(list) == 0 || list[0].Config["url"] != "rtsp://u:p@cam/s" {
			t.Fatalf("%+v %v", list, err)
		}
		if len(list) == 1 {
			if err := s.AddCamera(Camera{ID: "b", Name: "Door", Kind: "door", Config: map[string]string{"host": "h", "password": "x\"y"}}); err != nil {
				t.Fatal(err)
			}
		} else if c := list[1].Config; c["host"] != "h" || c["password"] != "x\"y" {
			t.Errorf("%v", c)
		}
		s.Close()
	}
}
