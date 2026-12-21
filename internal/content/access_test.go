package content

import (
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/chancelyg/memento/internal/auth"
	"github.com/chancelyg/memento/internal/config"
	"github.com/chancelyg/memento/internal/database"
)

func TestPermitDays(t *testing.T) {
	db, err := database.Open(t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	hash, _ := bcrypt.GenerateFromPassword([]byte("x"), bcrypt.MinCost)
	raw, _ := json.Marshal(map[string]any{"Username": "admin", "Hash": string(hash), "Zone": "UTC", "TTL": 7, "Secret": config.Token()})
	if _, err = db.Exec("INSERT INTO config VALUES(1,?,'{}')", string(raw)); err != nil {
		t.Fatal(err)
	}
	store, err := config.Load(db)
	if err != nil {
		t.Fatal(err)
	}
	if store.Get().PermitDays != 1 {
		t.Fatal("a database without the setting must get one day")
	}
	a := &Service{Config: store, Auth: &auth.Service{DB: db, Config: store}}
	p := &Article{Slug: "a", Password: "old"}
	allowed := func(p *Article, age time.Duration, sign func(string) string) bool {
		issued := strconv.FormatInt(time.Now().Add(-age).Unix(), 10)
		r := httptest.NewRequest("GET", "/p/a", nil)
		r.Header.Set("Cookie", "read-"+auth.Digest(p.Slug)+"="+issued+"."+sign(issued))
		return a.Allowed(r, p)
	}
	valid := func(issued string) string { return a.grant(p, issued) }
	const day = 24 * time.Hour
	// Changing the setting applies to permits already handed out.
	for _, days := range []int{1, 3, 7, 15} {
		if err = store.Update(func(c *config.Security, _ *sql.Tx) error { c.PermitDays = days; return nil }); err != nil {
			t.Fatal(err)
		}
		limit := time.Duration(days) * day
		if !allowed(p, limit-time.Minute, valid) || allowed(p, limit+time.Minute, valid) {
			t.Error("limit", days)
		}
	}
	if err = store.Update(func(c *config.Security, _ *sql.Tx) error { c.PermitDays = 0; return nil }); err != nil {
		t.Fatal(err)
	}
	if !allowed(p, 300*day, valid) {
		t.Error("unlimited permit expired")
	}
	if allowed(p, 0, func(string) string { return "forged" }) || allowed(&Article{Slug: "a", Password: "new"}, 0, valid) {
		t.Error("forged permit or permit for the previous password accepted")
	}
	if store.Update(func(c *config.Security, _ *sql.Tx) error { c.PermitDays = 2; return nil }) == nil {
		t.Error("unlisted number of days accepted")
	}
}
