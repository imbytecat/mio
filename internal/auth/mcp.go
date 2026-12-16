package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"strings"
	"time"
)

// A NULL profile grants access to all profiles. Deleting a profile must
// revoke scoped keys, never turn them into global ones.
const mcpSchema = `
CREATE TABLE IF NOT EXISTS mcp_keys(
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  digest BLOB NOT NULL UNIQUE,
  prefix TEXT NOT NULL,
  access INTEGER NOT NULL CHECK (access BETWEEN 1 AND 4),
  profile TEXT REFERENCES profiles(id) ON DELETE CASCADE,
  created INTEGER NOT NULL,
  expires INTEGER NOT NULL,
  last_used INTEGER NOT NULL DEFAULT 0
);
`

type MCPAccess int

const (
	MCPInspect MCPAccess = 1
	MCPRead    MCPAccess = 2
	MCPEdit    MCPAccess = 3
	MCPPublish MCPAccess = 4
)

type MCPKey struct {
	ID, Name, Prefix, ProfileID string
	Access                      MCPAccess
	Created, Expires, LastUsed  int64
}

var (
	ErrMCPKey         = errors.New("MCP 密钥无效或已过期")
	ErrMCPKeyNotFound = errors.New("指定的 MCP 密钥不存在")
	ErrMCPProfile     = errors.New("所选配置不存在，请重新选择")
)

const keyPrefix = "mio_mcp_"
const keyFields = "id, name, prefix, coalesce(profile, ''), access, created, expires, last_used"

func newMCPSecret() (string, string, []byte) {
	var random [32]byte
	rand.Read(random[:])
	secret := keyPrefix + base64.RawURLEncoding.EncodeToString(random[:])
	digest := sha256.Sum256([]byte(secret))
	return secret, secret[:len(keyPrefix)+8], digest[:]
}

func readMCPKey(row interface{ Scan(...any) error }) (MCPKey, error) {
	var k MCPKey
	err := row.Scan(&k.ID, &k.Name, &k.Prefix, &k.ProfileID, &k.Access, &k.Created, &k.Expires, &k.LastUsed)
	if errors.Is(err, sql.ErrNoRows) {
		return MCPKey{}, ErrMCPKeyNotFound
	}
	if err != nil {
		return MCPKey{}, ErrStorage
	}
	return k, nil
}

func (a *Auth) MCPKeys(ctx context.Context) ([]MCPKey, error) {
	rows, err := a.db.QueryContext(ctx, "SELECT "+keyFields+" FROM mcp_keys ORDER BY created DESC, rowid DESC")
	if err != nil {
		return nil, ErrStorage
	}
	defer rows.Close()
	var out []MCPKey
	for rows.Next() {
		k, err := readMCPKey(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	if rows.Err() != nil {
		return nil, ErrStorage
	}
	return out, nil
}

func (a *Auth) CreateMCPKey(ctx context.Context, name, profileID string, access MCPAccess, days int32) (MCPKey, string, error) {
	if access < MCPInspect || access > MCPPublish || days < 0 || days > 365 {
		return MCPKey{}, "", ErrMCPKey
	}
	now := time.Now().Unix()
	var expires int64
	if days != 0 {
		expires = now + int64(days)*86400
	}
	secret, prefix, digest := newMCPSecret()
	// Check the password generation in the same statement as the insert.
	// An in-flight request cannot issue a new key after a password reset.
	version := a.sessions.GetInt64(ctx, "generation")
	if version == 0 {
		return MCPKey{}, "", ErrSession
	}
	row := a.db.QueryRowContext(ctx, `INSERT INTO mcp_keys(id,name,prefix,digest,profile,access,created,expires)
		SELECT ?,?,?,?,nullif(?,''),?,?,? FROM admin WHERE id=1 AND generation=?
		AND (?='' OR EXISTS(SELECT 1 FROM profiles WHERE id=?)) RETURNING `+keyFields,
		rand.Text(), name, prefix, digest, profileID, access, now, expires, version, profileID, profileID)
	key, err := readMCPKey(row)
	if errors.Is(err, ErrMCPKeyNotFound) {
		if v, e := generation(a.db); e != nil || v != version {
			return MCPKey{}, "", ErrSession
		}
		return MCPKey{}, "", ErrMCPProfile
	}
	if err != nil {
		return MCPKey{}, "", err
	}
	return key, secret, nil
}

// RotateMCPKey replaces the secret atomically and starts a new validity
// period of the original length. The granted access never changes.
func (a *Auth) RotateMCPKey(ctx context.Context, id string) (MCPKey, string, error) {
	secret, prefix, digest := newMCPSecret()
	now := time.Now().Unix()
	row := a.db.QueryRowContext(ctx, `UPDATE mcp_keys SET digest=?,prefix=?,
		expires=CASE WHEN expires=0 THEN 0 ELSE ?+(expires-created) END,
		created=?,last_used=0 WHERE id=? RETURNING `+keyFields, digest, prefix, now, now, id)
	key, err := readMCPKey(row)
	if err != nil {
		return MCPKey{}, "", err
	}
	return key, secret, nil
}

func (a *Auth) RevokeMCPKey(ctx context.Context, id string) error {
	result, err := a.db.ExecContext(ctx, "DELETE FROM mcp_keys WHERE id=?", id)
	if err != nil {
		return ErrStorage
	}
	if n, err := result.RowsAffected(); err != nil {
		return ErrStorage
	} else if n == 0 {
		return ErrMCPKeyNotFound
	}
	return nil
}

// VerifyMCPKey runs for every MCP HTTP request. Only the digest and a
// non-secret display prefix are persisted. There is no session token cache.
func (a *Auth) VerifyMCPKey(ctx context.Context, secret string) (MCPKey, error) {
	if !strings.HasPrefix(secret, keyPrefix) || len(secret) != len(keyPrefix)+base64.RawURLEncoding.EncodedLen(32) {
		return MCPKey{}, ErrMCPKey
	}
	now := time.Now().Unix()
	digest := sha256.Sum256([]byte(secret))
	row := a.db.QueryRowContext(ctx, `UPDATE mcp_keys SET last_used=? WHERE digest=? AND
		(expires=0 OR expires>?) RETURNING `+keyFields, now, digest[:], now)
	key, err := readMCPKey(row)
	if errors.Is(err, ErrMCPKeyNotFound) {
		return MCPKey{}, ErrMCPKey
	}
	return key, err
}
