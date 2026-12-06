package service

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strconv"
	"time"
)

type WorkspaceMCPActor struct {
	Workspace, ID string
	Version       int64
}
type workspaceMCPKey struct{}

// Only the verified, in-process MCP transport supplies this value.
func WithWorkspaceMCP(ctx context.Context, actor WorkspaceMCPActor) context.Context {
	return context.WithValue(ctx, workspaceMCPKey{}, actor)
}
func WorkspaceMCPFrom(ctx context.Context) (WorkspaceMCPActor, bool) {
	actor, ok := ctx.Value(workspaceMCPKey{}).(WorkspaceMCPActor)
	return actor, ok
}

type WorkspaceMCPLink struct {
	Enabled    bool       `json:"enabled"`
	Version    int64      `json:"version"`
	Hint       string     `json:"hint,omitempty"`
	IssuedAt   *time.Time `json:"issued_at,omitempty"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	URL        string     `json:"url,omitempty"`
	Cipher     []byte     `json:"-"`
}
type WorkspaceMCPWrite struct {
	Hash, Cipher []byte
	Hint         string
}
type WorkspaceMCPStore interface {
	Link(context.Context, string, string, string, int64, func(int64) (WorkspaceMCPWrite, error)) (WorkspaceMCPLink, error)
	AuthenticateLink(context.Context, []byte) (WorkspaceMCPActor, error)
}
type WorkspaceMCP struct {
	Store  WorkspaceMCPStore
	Secret []byte
	Origin string
}

func (s *WorkspaceMCP) aead() (cipher.AEAD, error) {
	key := hmac.New(sha256.New, s.Secret)
	key.Write([]byte("kiko/workspace-mcp/link-encryption/v1"))
	block, err := aes.NewCipher(key.Sum(nil))
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}
func linkAAD(w string, v int64) []byte { return []byte(w + "/" + strconv.FormatInt(v, 10)) }
func (s *WorkspaceMCP) Manage(ctx context.Context, w, actor, action string, version int64) (WorkspaceMCPLink, error) {
	create := func(v int64) (WorkspaceMCPWrite, error) {
		var raw [32]byte
		if _, err := rand.Read(raw[:]); err != nil {
			return WorkspaceMCPWrite{}, err
		}
		token := base64.RawURLEncoding.EncodeToString(raw[:])
		a, err := s.aead()
		if err != nil {
			return WorkspaceMCPWrite{}, err
		}
		hash := sha256.Sum256(raw[:])
		return WorkspaceMCPWrite{Hash: hash[:], Cipher: a.Seal(nil, nil, []byte(token), linkAAD(w, v)), Hint: token[len(token)-6:]}, nil
	}
	l, err := s.Store.Link(ctx, w, actor, action, version, create)
	if err != nil {
		return WorkspaceMCPLink{}, err
	}
	if action == "reveal" || action == "create" || action == "rotate" {
		a, err := s.aead()
		if err != nil {
			return WorkspaceMCPLink{}, err
		}
		token, err := a.Open(nil, nil, l.Cipher, linkAAD(w, l.Version))
		if err != nil {
			return WorkspaceMCPLink{}, errors.New("workspace link decryption failed")
		}
		l.URL = s.Origin + "/mcp/workspace/" + string(token)
	}
	l.Cipher = nil
	return l, nil
}
func (s *WorkspaceMCP) Authenticate(ctx context.Context, token string) (WorkspaceMCPActor, error) {
	raw, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if len(token) != 43 || err != nil || len(raw) != 32 {
		return WorkspaceMCPActor{}, Fail("invalid_mcp_link", 401, "MCP 链接无效")
	}
	hash := sha256.Sum256(raw)
	return s.Store.AuthenticateLink(ctx, hash[:])
}
