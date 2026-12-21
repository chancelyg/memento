package config

import (
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	_ "time/tzdata"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/crypto/ssh"
)

// Security is stored as JSON in config.security. Field names are the JSON keys
// of existing databases; unknown keys such as the former Listen are ignored.
type Security struct {
	Origin, Username, Hash, TOTP, Zone string
	TTL                                int
	// PermitDays is how long a browser may read a protected article after
	// entering its password; 0 means no limit.
	PermitDays int
	// Repository is a clone URL: https://, ssh:// or user@host:path.
	Repository, Branch, Webhook string
	// Hooked is when GitHub last delivered a correctly signed webhook for
	// this repository (Unix seconds); zero until the current secret is used.
	Hooked int64
	// DeployKey is an unencrypted OpenSSH private key for SSH repositories.
	// It is never sent back to a browser; only its public half is shown.
	DeployKey string
	// PlantUML is a PlantUML server address. When set, refreshes render
	// plantuml code blocks of public articles to SVG through it.
	PlantUML string
	// Secret signs reading permits. It is independent of TOTP, which is optional.
	Secret string
	// MustChangePassword limits the session to changing the password.
	MustChangePassword bool
}

// Permits are the values PermitDays accepts.
var Permits = []int{1, 3, 7, 15, 0}

// decode reads a stored configuration. Databases written before PermitDays
// existed get one day, not the unlimited zero value.
func decode(raw []byte) (Security, error) {
	c := Security{PermitDays: 1}
	err := json.Unmarshal(raw, &c)
	return c, err
}

// Token returns 32 random bytes in hex.
func Token() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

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
	if !slices.Contains(Permits, c.PermitDays) {
		return errors.New("article permit days must be 1, 3, 7, 15 or 0")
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
	if c.PlantUML != "" && !ValidPlantUML(c.PlantUML) {
		return errors.New("invalid PlantUML server")
	}
	if c.DeployKey != "" {
		if _, err := PublicKey(c.DeployKey); err != nil {
			return err
		}
	}
	if c.Zone == "" {
		return errors.New("invalid diary timezone")
	}
	if _, err := time.LoadLocation(c.Zone); err != nil {
		return errors.New("invalid diary timezone")
	}
	return nil
}

var (
	httpsRepo = regexp.MustCompile(`^https://[A-Za-z0-9][A-Za-z0-9.-]*(:[0-9]+)?/[A-Za-z0-9._~/-]+$`)
	sshRepo   = regexp.MustCompile(`^ssh://([A-Za-z0-9][A-Za-z0-9._-]*@)?[A-Za-z0-9][A-Za-z0-9.-]*(:[0-9]+)?/[A-Za-z0-9._~/-]+$`)
	scpRepo   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*@[A-Za-z0-9][A-Za-z0-9.-]*:[A-Za-z0-9._~][A-Za-z0-9._~/-]*$`)
	branchRE  = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]*$`)
)

// ValidRepo accepts HTTPS and SSH clone URLs without embedded credentials,
// so no other Git transport (file, ext) can be reached from the settings.
func ValidRepo(c Security) bool {
	return (httpsRepo.MatchString(c.Repository) || SSHRepo(c.Repository)) && branchRE.MatchString(c.Branch)
}

// ValidPlantUML accepts an HTTP(S) server address without credentials,
// query or trailing slash, such as https://www.plantuml.com/plantuml.
func ValidPlantUML(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != "" && u.User == nil &&
		u.RawQuery == "" && u.Fragment == "" && !strings.HasSuffix(s, "/") && !strings.ContainsAny(s, " \t\r\n?#") && len(s) <= 200
}

// SSHRepo reports whether url is fetched over SSH.
func SSHRepo(url string) bool { return sshRepo.MatchString(url) || scpRepo.MatchString(url) }

// RepoName returns "owner/name" from the last two path segments, the form
// webhook payloads use as repository.full_name.
func RepoName(url string) string {
	if i := strings.Index(url, "://"); i >= 0 {
		url = url[i+3:]
		url = url[strings.Index(url, "/")+1:]
	} else if i = strings.Index(url, ":"); i >= 0 {
		url = url[i+1:]
	}
	parts := strings.Split(strings.Trim(strings.TrimSuffix(url, ".git"), "/"), "/")
	if len(parts) < 2 {
		return ""
	}
	return parts[len(parts)-2] + "/" + parts[len(parts)-1]
}

// PublicKey checks a deploy key and returns its public half in
// authorized_keys form. Passphrase-protected keys are refused because the
// service has nobody to type the passphrase.
func PublicKey(private string) (string, error) {
	if len(private) > 16<<10 {
		return "", errors.New("部署密钥过长")
	}
	signer, err := ssh.ParsePrivateKey([]byte(private))
	var protected *ssh.PassphraseMissingError
	if errors.As(err, &protected) {
		return "", errors.New("部署密钥不能设置口令")
	}
	if err != nil {
		return "", errors.New("无法识别的 SSH 私钥")
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey()))) + " memento", nil
}

// NewDeployKey returns a fresh Ed25519 private key in OpenSSH format.
func NewDeployKey() string {
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}
	block, err := ssh.MarshalPrivateKey(key, "memento")
	if err != nil {
		panic(err)
	}
	return string(pem.EncodeToMemory(block))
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

// Load reads and validates the stored configuration.
func Load(db *sql.DB) (*Store, error) {
	s := &Store{DB: db}
	var raw []byte
	if err := db.QueryRow("SELECT security FROM config WHERE id=1").Scan(&raw); err != nil {
		return nil, errors.New("configuration row is missing")
	}
	c, err := decode(raw)
	if err != nil {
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
	s.p.Store(&snapshot{c, zone})
	return nil
}

// Get returns a copy of the current configuration.
func (s *Store) Get() Security { return s.p.Load().security }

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
	c, err := decode(raw)
	if err != nil {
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
