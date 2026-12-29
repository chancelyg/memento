package app

import (
	"database/sql"
	"fmt"
	"log"

	"golang.org/x/crypto/bcrypt"

	"github.com/chancelyg/memento/internal/auth"
	"github.com/chancelyg/memento/internal/comment"
	"github.com/chancelyg/memento/internal/config"
	"github.com/chancelyg/memento/internal/content"
	"github.com/chancelyg/memento/internal/database"
	"github.com/chancelyg/memento/internal/favorite"
	"github.com/chancelyg/memento/internal/httpx"
	"github.com/chancelyg/memento/internal/phrase"
	"github.com/chancelyg/memento/internal/setting"
	"github.com/chancelyg/memento/internal/web"
)

// initialize creates a new site with a random administrator password and
// returns that password. The first login must replace it.
func initialize(dir string) (string, error) {
	password := auth.RandomPassword()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	if err != nil {
		return "", err
	}
	c := config.Security{Username: "admin", Hash: string(hash), Zone: "Asia/Shanghai", TTL: 7, PermitDays: 1, Branch: "main", Secret: config.Token(), MustChangePassword: true}
	if err = config.Validate(c); err != nil {
		return "", err
	}
	db, err := database.Open(dir, true)
	if err != nil {
		return "", err
	}
	defer db.Close()
	if _, err = db.Exec("INSERT INTO config VALUES(1,?,?)", httpx.Marshal(c), httpx.Marshal(setting.Site{Name: "Memento", Welcome: "你好。", Nickname: c.Username})); err != nil {
		return "", err
	}
	return password, nil
}

func openApp(dir string) (*web.Server, error) {
	db, err := database.Open(dir, false)
	if err != nil {
		return nil, err
	}
	server, err := assemble(dir, db)
	if err != nil {
		db.Close()
		return nil, err
	}
	return server, nil
}

func assemble(dir string, db *sql.DB) (*web.Server, error) {
	cfg, err := config.Load(db)
	if err != nil {
		return nil, fmt.Errorf("configuration: %w", err)
	}
	templates, err := web.Templates()
	if err != nil {
		return nil, err
	}
	sessions := &auth.Service{DB: db, Config: cfg}
	articles := &content.Service{Config: cfg, Dir: dir, Auth: sessions}
	if err := articles.Load(); err != nil {
		return nil, err
	}
	settings := &setting.Service{DB: db, Auth: sessions, Content: articles}
	if err := settings.SyncAbout(); err != nil {
		return nil, fmt.Errorf("about page: %w", err)
	}
	articles.Published = func() {
		if err := settings.SyncAbout(); err != nil {
			log.Printf("about page not updated: %v", err)
		}
	}
	return &web.Server{
		DB:        db,
		Config:    cfg,
		Templates: templates,
		Auth:      sessions,
		Content:   articles,
		Settings:  settings,
		Comments:  &comment.Service{DB: db, Auth: sessions, Content: articles, Settings: settings},
		Favorites: &favorite.Service{DB: db, Auth: sessions},
		Phrases:   &phrase.Service{DB: db, Auth: sessions},
	}, nil
}
