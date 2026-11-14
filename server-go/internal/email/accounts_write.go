package email

import (
	"crypto/rand"
	"database/sql"
	"log"
	"math"
	"math/big"
	"net/http"

	"github.com/yetone/alma/server-go/internal/dbrow"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

// ---- account writes ----------------------------------------------------------

// accountDB is db() for an account write: it also needs Node's
// syncRunners.
func (s *Service) accountDB() (*sql.DB, error) {
	if s == nil || s.SyncRunners == nil {
		return nil, errDefer
	}
	return s.db()
}

// syncRunners is emailChannelManager.syncRunners(); a failure is logged
// (the row is committed).
func (s *Service) syncRunners(r *http.Request) {
	if err := s.SyncRunners(r.Context()); err != nil {
		log.Printf("[email] syncRunners: %v", err)
	}
}

// accountID is `em_${Math.random().toString(36).slice(2, 10)}`.
func accountID() string {
	const digits = "0123456789abcdefghijklmnopqrstuvwxyz"
	b := []byte("em_")
	for range 8 {
		n, _ := rand.Int(rand.Reader, big.NewInt(36))
		b = append(b, digits[n.Int64()])
	}
	return string(b)
}

// required is `typeof v === 'string' && v.trim()`.
func required(b *jsonx.Object, key string) (string, bool) {
	v, ok := b.Val(key).(string)
	return v, ok && jsonx.TrimJS(v) != ""
}

// port is `Number(b[key]) || def`, bound as an integer; errDefer where
// better-sqlite3 would bind something else (a fraction, a huge number) or
// Number() would run on an object or array.
func port(b *jsonx.Object, key string, def int64) (int64, error) {
	v, ok := b.Get(key)
	if !ok {
		return def, nil
	}
	var n float64
	switch x := v.(type) {
	case nil, bool, float64, string:
		n = jsonx.ToNumber(x)
	default:
		return 0, errDefer
	}
	if n == 0 || math.IsNaN(n) {
		return def, nil
	}
	if n != math.Trunc(n) || math.Abs(n) > 1<<53-1 {
		return 0, errDefer
	}
	return int64(n), nil
}

// publicAccount is accountPublic: the row without its password.
func publicAccount(a *jsonx.Object) *jsonx.Object {
	a.Delete("password")
	return a
}

func (s *Service) createAccount(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	db, err := s.accountDB()
	if err != nil {
		return err
	}
	b, ok := jsonBody(r, body, over)
	if !ok {
		return errDefer
	}
	vals := map[string]string{}
	for _, field := range []string{"email", "imapHost", "smtpHost", "username", "password"} {
		v, ok := required(b, field)
		if !ok {
			httpx.Error(w, r, http.StatusBadRequest, field+" is required")
			return nil
		}
		vals[field] = v
	}
	name := jsonx.TrimJS(vals["email"])
	if n, ok := required(b, "name"); ok {
		name = jsonx.TrimJS(n)
	}
	imapPort, err := port(b, "imapPort", 993)
	if err != nil {
		return err
	}
	smtpPort, err := port(b, "smtpPort", 465)
	if err != nil {
		return err
	}
	// x !== false
	flag := func(key string) int64 {
		if v, ok := b.Get(key); ok && v == false {
			return 0
		}
		return 1
	}
	now := dbrow.Now()
	// Drizzle's insert: every column, defaults bound as parameters.
	args := []any{
		accountID(), name, jsonx.TrimJS(vals["email"]), jsonx.TrimJS(vals["imapHost"]), imapPort, flag("imapSecure"),
		jsonx.TrimJS(vals["smtpHost"]), smtpPort, flag("smtpSecure"), jsonx.TrimJS(vals["username"]), vals["password"],
		flag("enabled"), int64(1), int64(0), nil, nil, "unknown", nil, now, now,
	}
	var account *jsonx.Object
	err = writeTx(r.Context(), db, func(tx *sql.Tx) error {
		marks := "?"
		for range len(args) - 1 {
			marks += ", ?"
		}
		a, err := accountsTable.Scan(tx.QueryRow(`INSERT INTO "email_accounts" (`+accountsTable.Columns()+`) VALUES (`+marks+`) RETURNING `+accountsTable.Columns(), args...))
		if err != nil {
			return err
		}
		account = a
		return nil
	})
	if err != nil {
		return err
	}
	s.syncRunners(r)
	httpx.JSON(w, r, http.StatusOK, publicAccount(account))
	return nil
}

func (s *Service) updateAccount(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	db, err := s.accountDB()
	if err != nil {
		return err
	}
	in, ok := jsonBody(r, body, over)
	if !ok {
		return errDefer
	}
	updates := in.Clone()
	for _, k := range []string{"id", "createdAt", "lastUid", "uidValidity"} {
		updates.Delete(k)
	}
	if p, ok := updates.Val("password").(string); ok && p == "" {
		updates.Delete("password")
	}
	updates.Set("updatedAt", dbrow.Now())
	set, args, err := accountsTable.UpdateSet(updates)
	if err != nil {
		return err
	}
	id := router.Param(r, "id")
	var account *jsonx.Object
	err = writeTx(r.Context(), db, func(tx *sql.Tx) error {
		a, err := accountsTable.Scan(tx.QueryRow(`UPDATE "email_accounts" SET `+set+` WHERE "id" = ? RETURNING `+accountsTable.Columns(), append(args, id)...))
		if err == sql.ErrNoRows {
			return nil
		}
		if err != nil {
			return err
		}
		account = a
		return nil
	})
	if err != nil {
		return err
	}
	if account == nil {
		httpx.Error(w, r, http.StatusNotFound, "Account not found")
		return nil
	}
	s.syncRunners(r)
	httpx.JSON(w, r, http.StatusOK, publicAccount(account))
	return nil
}

func (s *Service) deleteAccount(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	db, err := s.accountDB()
	if err != nil {
		return err
	}
	id := router.Param(r, "id")
	found := false
	err = writeTx(r.Context(), db, func(tx *sql.Tx) error {
		if _, err := tx.Exec(`DELETE FROM "inbox_items" WHERE "account_id" = ?`, id); err != nil {
			return err
		}
		res, err := tx.Exec(`DELETE FROM "email_accounts" WHERE "id" = ?`, id)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		found = n > 0
		return err
	})
	if err != nil {
		return err
	}
	s.syncRunners(r)
	if !found {
		httpx.Error(w, r, http.StatusNotFound, "Account not found")
		return nil
	}
	res := jsonx.NewObject()
	res.Set("success", true)
	httpx.JSON(w, r, http.StatusOK, res)
	return nil
}
