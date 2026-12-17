package config

import (
	"crypto/rand"
	"database/sql"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	_ "time/tzdata"

	"golang.org/x/crypto/bcrypt"
)

// Security is stored as JSON in config.security. Field names are the JSON keys
// of existing databases; unknown keys such as the former Listen are ignored.
type Security struct {
	Origin, Username, Hash, TOTP, Zone string
	TTL                                int
	Keys                               map[string]string
	Repository, Branch, Webhook        string
	// Secret signs reading permits. It is independent of TOTP, which is optional.
	Secret string
	// MustChangePassword limits the session to changing the password.
	MustChangePassword bool
}

// Token returns 32 random bytes in hex.
func Token() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// Scopes lists the purposes an API key can be issued for.
var Scopes = []string{"favorites", "diaries", "comments", "refresh", "site"}

func ValidOrigin(s string) bool {
	u, e := url.Parse(s)
	return e == nil && u.Hostname() != "" && (u.Scheme == "https" || u.Scheme == "http") && s == u.Scheme+"://"+u.Host
}

// ValidTOTP accepts the base32 secrets this program generates.
func ValidTOTP(s string) bool {
	b, err := base32.StdEncoding.DecodeString(s)
	return err == nil && len(b) >= 20
}

func Validate(c Security) error {
	if c.Origin != "" && !ValidOrigin(c.Origin) {
		return errors.New("invalid site address")
	}
	if name := strings.TrimSpace(c.Username); name == "" || name != c.Username || len([]rune(name)) > 30 {
		return errors.New("invalid username")
	}
	if c.TTL < 1 || c.TTL > 365 {
		return errors.New("session days must be 1..365")
	}
	if _, err := bcrypt.Cost([]byte(c.Hash)); err != nil {
		return errors.New("invalid password hash")
	}
	if c.TOTP != "" && !ValidTOTP(c.TOTP) {
		return errors.New("invalid TOTP configuration")
	}
	if len(c.Secret) < 32 {
		return errors.New("invalid signing secret")
	}
	if c.Repository != "" && (!ValidRepo(c) || len(c.Webhook) < 32) {
		return errors.New("invalid repository configuration")
	}
	if c.Zone == "" {
		return errors.New("invalid diary timezone")
	}
	if _, err := time.LoadLocation(c.Zone); err != nil {
		return errors.New("invalid diary timezone")
	}
	return nil
}

func ValidRepo(c Security) bool {
	return regexp.MustCompile(`^[a-zA-Z0-9_-]+/[a-zA-Z0-9_-][a-zA-Z0-9_.-]*$`).MatchString(c.Repository) && regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]*$`).MatchString(c.Branch)
}

type snapshot struct {
	security Security
	zone     *time.Location
}

// Store holds the current configuration. Readers get an immutable snapshot;
// Update writes the database first and only then publishes the new snapshot.
type Store struct {
	DB *sql.DB
	mu sync.Mutex
	p  atomic.Pointer[snapshot]
}

func clone(c Security) Security {
	keys := make(map[string]string, len(c.Keys))
	for k, v := range c.Keys {
		keys[k] = v
	}
	c.Keys = keys
	return c
}

// Load reads and validates the stored configuration.
func Load(db *sql.DB) (*Store, error) {
	s := &Store{DB: db}
	var raw []byte
	if err := db.QueryRow("SELECT security FROM config WHERE id=1").Scan(&raw); err != nil {
		return nil, errors.New("configuration row is missing")
	}
	var c Security
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, errors.New("configuration is not valid JSON")
	}
	if c.Secret == "" {
		// Databases created before reading permits had their own key.
		c.Secret = Token()
		b, _ := json.Marshal(c)
		if _, err := db.Exec("UPDATE config SET security=? WHERE id=1", b); err != nil {
			return nil, err
		}
	}
	if err := s.publish(c); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) publish(c Security) error {
	if err := Validate(c); err != nil {
		return err
	}
	zone, err := time.LoadLocation(c.Zone)
	if err != nil {
		return err
	}
	s.p.Store(&snapshot{clone(c), zone})
	return nil
}

// Get returns a copy of the current configuration.
func (s *Store) Get() Security { return clone(s.p.Load().security) }

func (s *Store) Zone() *time.Location { return s.p.Load().zone }

// Update applies change to the latest stored configuration inside one
// transaction. change may run further statements on tx; any error rolls back.
func (s *Store) Update(change func(c *Security, tx *sql.Tx) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var raw []byte
	if err = tx.QueryRow("SELECT security FROM config WHERE id=1").Scan(&raw); err != nil {
		return err
	}
	var c Security
	if err = json.Unmarshal(raw, &c); err != nil {
		return err
	}
	if err = change(&c, tx); err != nil {
		return err
	}
	if err = Validate(c); err != nil {
		return err
	}
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	if _, err = tx.Exec("UPDATE config SET security=? WHERE id=1", b); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	return s.publish(c)
}
