package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/auth"
)

type bot struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Scope string `json:"scope"`
}

type browserSessionKey struct{}

func draftOwner(ctx context.Context) string {
	if info := auth.TokenInfoFromContext(ctx); info != nil {
		return "bot/" + info.UserID
	}
	id, _ := ctx.Value(browserSessionKey{}).(string)
	return id
}

func (s *Service) bots() ([]bot, error) {
	rows, err := s.db.Query("SELECT id,label,scope FROM bots ORDER BY rowid")
	if err != nil {
		return nil, storageError
	}
	defer rows.Close()
	out := []bot{}
	for rows.Next() {
		var b bot
		if rows.Scan(&b.ID, &b.Label, &b.Scope) != nil {
			return nil, storageError
		}
		out = append(out, b)
	}
	if rows.Err() != nil {
		return nil, storageError
	}
	return out, nil
}

func (s *Service) addBot(r *http.Request) (any, error) {
	var req struct{ Label, Scope string }
	if err := decode(r.Body, &req); err != nil {
		return nil, err
	}
	label := strings.TrimSpace(req.Label)
	if label == "" || (req.Scope != "read" && req.Scope != "routing" && req.Scope != "admin") {
		return nil, errors.New("请填写机器人名称并选择权限")
	}
	key := "mio_" + rand.Text()
	digest := sha256.Sum256([]byte(key))
	if _, err := s.db.Exec("INSERT INTO bots(id,digest,label,scope) VALUES(?,?,?,?)", rand.Text(), digest[:], label, req.Scope); err != nil {
		return nil, storageError
	}
	return map[string]string{"key": key}, nil
}

func (s *Service) deleteBot(r *http.Request) (any, error) {
	if _, err := s.db.Exec("DELETE FROM bots WHERE id=?", r.PathValue("id")); err != nil {
		return nil, storageError
	}
	return true, nil
}

func (s *Service) verifyBot(ctx context.Context, key string, r *http.Request) (*auth.TokenInfo, error) {
	digest := sha256.Sum256([]byte(key))
	var id, scope string
	err := s.db.QueryRowContext(ctx, "SELECT id,scope FROM bots WHERE digest=?", digest[:]).Scan(&id, &scope)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, auth.ErrInvalidToken
	}
	if err != nil {
		return nil, storageError
	}
	return &auth.TokenInfo{UserID: id, Scopes: []string{scope}, Extra: map[string]any{"origin": requestOrigin(r)}}, nil
}
