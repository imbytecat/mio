package auth

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
	"testing"
)

// A database keeps the tables it was created with, those of this package and
// of store. Whoever changes any raises format in store, so that Mio refuses
// the databases created before.
func TestFormatCoversTables(t *testing.T) {
	a := newAuth(t)
	var format int
	var tables string
	if err := a.db.QueryRow(`SELECT user_version, (SELECT group_concat(sql, ';' ORDER BY name) FROM sqlite_schema) FROM pragma_user_version`).Scan(&format, &tables); err != nil {
		t.Fatal(err)
	}
	layout := regexp.MustCompile(`--[^\n]*`).ReplaceAllString(tables, "")
	sum := sha256.Sum256([]byte(strings.Join(strings.Fields(layout), " ")))
	const of, want = 3, "17fe3fb82d07a92d"
	if got := hex.EncodeToString(sum[:8]); format != of || got != want {
		t.Errorf("the tables are not those of format %d any more: raise format, then expect %q here", of, got)
	}
}
