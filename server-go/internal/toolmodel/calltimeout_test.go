package toolmodel

import (
	"testing"
	"time"
)

func TestCallTimeout(t *testing.T) {
	_, db := setup(t)
	const own = 25 * time.Second
	if got := CallTimeout(nil, own); got != own {
		t.Fatalf("no database: %s", got)
	}
	if got := CallTimeout(db, own); got != own {
		t.Fatalf("no settings row: %s", got)
	}
	for data, want := range map[string]time.Duration{
		`{}`:                                      own,
		`{"network":1}`:                           own,
		`{"network":{"toolModelTimeout":0}}`:      own,
		`{"network":{"toolModelTimeout":-1}}`:     own,
		`{"network":{"toolModelTimeout":"9"}}`:    own,
		`{"network":{"toolModelTimeout":90000}}`:  90 * time.Second,
		`{"network":{"toolModelTimeout":5}}`:      10 * time.Second,
		`{"network":{"toolModelTimeout":9e300}}`:  time.Hour,
		`{"network":{"streamIdleTimeout":90000}}`: own,
	} {
		db.Exec(`DELETE FROM app_settings`)
		if _, err := db.Exec(`INSERT INTO app_settings VALUES ('default', ?, '', '')`, data); err != nil {
			t.Fatal(err)
		}
		if got := CallTimeout(db, own); got != want {
			t.Errorf("%s: %s, want %s", data, got, want)
		}
	}
}
