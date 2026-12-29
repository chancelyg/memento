package comment

import (
	"testing"

	"github.com/chancelyg/memento/internal/content"
	"github.com/chancelyg/memento/internal/database"
	"github.com/chancelyg/memento/internal/setting"
)

func TestUnindexedThreadHiddenFromHome(t *testing.T) {
	db, err := database.Open(t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`INSERT INTO config VALUES(1,'{}','{}');
 INSERT INTO comments(slug,author,body,status,owner,created)
 VALUES('missing','', 'text','approved',1,'2025-01-01')`)
	if err != nil {
		t.Fatal(err)
	}
	articles := &content.Service{}
	if err = articles.Load(); err != nil {
		t.Fatal(err)
	}
	svc := Service{DB: db, Content: articles, Settings: &setting.Service{DB: db}}
	if len(svc.List("", "", false, 3, 0)) != 0 {
		t.Error("orphaned thread on homepage")
	}
	if rows := svc.List("", "", true, 30, 0); len(rows) != 1 || rows[0].Author != "站长" {
		t.Error("missing thread in moderation")
	}
	if _, err = db.Exec(`INSERT INTO comments(slug,author,body,status,owner,created) VALUES('missing','甲','a','pending',0,'2025-01-02'),('missing','乙','b','rejected',0,'2025-01-03')`); err != nil {
		t.Fatal(err)
	}
	// Spam stays in the moderation list, but never becomes public.
	if rows := svc.List("", "", true, 30, 0); len(rows) != 3 || rows[0].Status != "rejected" || rows[1].Status != "pending" {
		t.Error("moderation list", rows)
	}
	if rows := svc.List("", "rejected", true, 30, 0); len(rows) != 1 || rows[0].Author != "乙" {
		t.Error("filtered list", rows)
	}
	if rows := svc.List("missing", "", false, 30, 0); len(rows) != 1 || rows[0].Status != "approved" {
		t.Error("public list", rows)
	}
}
