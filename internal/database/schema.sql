PRAGMA user_version=5;
CREATE TABLE config(id INTEGER PRIMARY KEY CHECK(id=1), security TEXT NOT NULL, site TEXT NOT NULL);
CREATE TABLE sessions(token TEXT PRIMARY KEY, csrf TEXT NOT NULL, expires INTEGER NOT NULL);
CREATE TABLE challenges(token TEXT PRIMARY KEY, expires INTEGER NOT NULL, attempts INTEGER NOT NULL DEFAULT 0);
CREATE TABLE otp(id INTEGER PRIMARY KEY CHECK(id=1), step INTEGER NOT NULL);
INSERT INTO otp VALUES(1,-1);
CREATE TABLE comments(id INTEGER PRIMARY KEY AUTOINCREMENT, slug TEXT NOT NULL, parent INTEGER REFERENCES comments(id), author TEXT NOT NULL, body TEXT NOT NULL, status TEXT NOT NULL CHECK(status IN ('pending','approved','rejected')), owner INTEGER NOT NULL, created TEXT NOT NULL, site TEXT NOT NULL DEFAULT '', email TEXT NOT NULL DEFAULT '');
CREATE INDEX comment_target ON comments(slug,status,id);
CREATE TABLE site_banner(id INTEGER PRIMARY KEY CHECK(id=1), revision TEXT NOT NULL, image BLOB NOT NULL);
CREATE TABLE favorites (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    type          TEXT NOT NULL CHECK (type IN ('game','movie','book')),
    name          TEXT NOT NULL,
    url           TEXT,
    aka           TEXT,
    genres        TEXT,
    release_date  TEXT,
    rating        REAL,
    summary       TEXT,
    extra         TEXT NOT NULL DEFAULT '{}',
    image         BLOB,
    image_mime    TEXT,
    sort_date     TEXT NOT NULL,
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL
);
CREATE INDEX idx_favorites_type ON favorites(type);
CREATE INDEX idx_favorites_sort ON favorites(sort_date DESC, id DESC);
CREATE TABLE diaries(id INTEGER PRIMARY KEY AUTOINCREMENT, content TEXT NOT NULL, create_date TEXT NOT NULL, created_at TEXT, updated_at TEXT, version INTEGER NOT NULL DEFAULT 1 CHECK(version>0), deleted_at TEXT);
CREATE INDEX diary_date ON diaries(create_date DESC,id DESC) WHERE deleted_at IS NULL;
CREATE TABLE api_keys(id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, prefix TEXT NOT NULL, digest TEXT NOT NULL UNIQUE, created INTEGER NOT NULL, expires INTEGER);
CREATE TABLE site_icon(id INTEGER PRIMARY KEY CHECK(id=1), revision TEXT NOT NULL, image BLOB NOT NULL);
CREATE TABLE phrases(id INTEGER PRIMARY KEY AUTOINCREMENT, body TEXT NOT NULL, source TEXT NOT NULL, private INTEGER NOT NULL CHECK(private IN (0,1)), created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE INDEX phrase_date ON phrases(created_at DESC,id DESC);
