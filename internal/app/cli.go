package app

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/term"

	"github.com/chancelyg/memento/internal/auth"
	"github.com/chancelyg/memento/internal/config"
	"github.com/chancelyg/memento/internal/database"
)

const usage = "usage: memento [serve|refresh|reset-admin|hash-password|version]"

// Version is set at build time with
// -ldflags "-X github.com/chancelyg/memento/internal/app.Version=v2.0.0".
var Version = "dev"

// loadEnv sets variables from a .env file in the working directory without
// replacing values already present in the environment.
func loadEnv(path string) error {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	lines := bufio.NewScanner(f)
	for n := 1; lines.Scan(); n++ {
		line := strings.TrimSpace(lines.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(strings.TrimPrefix(line, "export "), "=")
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		if !ok || key == "" || strings.ContainsAny(key, " \t") {
			return fmt.Errorf("%s:%d: expected KEY=VALUE", path, n)
		}
		if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
			value = value[1 : len(value)-1]
		}
		if _, set := os.LookupEnv(key); !set {
			os.Setenv(key, value)
		}
	}
	return lines.Err()
}

func env(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func Run(args []string) error {
	cmd := "serve"
	if len(args) > 0 {
		cmd = args[0]
		args = args[1:]
	}
	if len(args) != 0 {
		return errors.New(usage)
	}
	if cmd == "version" {
		fmt.Println(Version)
		return nil
	}
	if err := loadEnv(".env"); err != nil {
		return err
	}
	dir := env("MEMENTO_DATA", "data")
	listen := env("MEMENTO_LISTEN", "127.0.0.1:23457")
	switch cmd {
	case "hash-password":
		return hashPassword()
	case "reset-admin":
		return resetAdmin(dir)
	case "serve", "refresh":
	default:
		return errors.New(usage)
	}
	if !database.Exists(dir) {
		if cmd == "refresh" {
			return fmt.Errorf("no database in %s; run serve once to create the site", dir)
		}
		password, err := initialize(dir)
		if err != nil {
			return err
		}
		fmt.Printf("Created a new site in %s\nAdministrator: admin\nInitial password: %s\nChange it at the first login.\n", dir, password)
	}
	a, err := openApp(dir)
	if err != nil {
		return err
	}
	defer a.DB.Close()
	if cmd == "refresh" {
		return a.Content.Update("")
	}
	if _, _, err = net.SplitHostPort(listen); err != nil {
		return fmt.Errorf("MEMENTO_LISTEN: %w", err)
	}
	server := http.Server{Addr: listen, Handler: a.Router(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 90 * time.Second, IdleTimeout: 60 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	result := make(chan error, 1)
	go func() { result <- server.ListenAndServe() }()
	fmt.Printf("Memento %s listening on %s\n", Version, listen)
	select {
	case err := <-result:
		return err
	case <-ctx.Done():
		drain, cancel := context.WithTimeout(context.Background(), 75*time.Second)
		defer cancel()
		err := server.Shutdown(drain)
		a.Content.Wait()
		return err
	}
}

// hashPassword prints a bcrypt hash for an article's password_hash field.
func hashPassword() error {
	if !term.IsTerminal(0) || !term.IsTerminal(1) {
		return errors.New("interactive terminal required")
	}
	fmt.Fprint(os.Stderr, "Password: ")
	pass, err := term.ReadPassword(0)
	fmt.Fprintln(os.Stderr)
	if err != nil || len(pass) == 0 || len(pass) > 72 {
		return errors.New("password must be 1..72 bytes")
	}
	hash, err := bcrypt.GenerateFromPassword(pass, 12)
	if err != nil {
		return err
	}
	fmt.Println(string(hash))
	return nil
}

// resetAdmin recovers access: a new random password, TOTP off and every
// session revoked. API keys stay valid.
func resetAdmin(dir string) error {
	db, err := database.Open(dir, false)
	if err != nil {
		return err
	}
	defer db.Close()
	store, err := config.Load(db)
	if err != nil {
		return err
	}
	password := auth.RandomPassword()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	if err != nil {
		return err
	}
	err = store.Update(func(c *config.Security, tx *sql.Tx) error {
		c.Hash, c.TOTP, c.MustChangePassword = string(hash), "", true
		_, e := tx.Exec("DELETE FROM sessions;DELETE FROM challenges")
		return e
	})
	if err != nil {
		return err
	}
	fmt.Printf("Administrator: %s\nNew password: %s\nTOTP is off. Change the password at the next login.\n", store.Get().Username, password)
	return nil
}
