// Package auth checks Supabase access tokens by asking Supabase Auth who the
// token belongs to (GET /auth/v1/user). That works whatever signing keys the
// project uses. Answers are cached briefly by token hash.
package auth

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"
)

var ErrUnauthorized = errors.New("sign in again")

type User struct {
	ID    string `json:"id"`
	Email string `json:"email"`
}

type Verifier struct {
	SupabaseURL string
	AnonKey     string
	Client      *http.Client
	TTL         time.Duration

	mu    sync.Mutex
	cache map[[32]byte]entry
}

type entry struct {
	u   User
	exp time.Time
}

func (v *Verifier) Verify(ctx context.Context, token string) (User, error) {
	if token == "" {
		return User{}, ErrUnauthorized
	}
	key := sha256.Sum256([]byte(token))
	now := time.Now()
	v.mu.Lock()
	if e, ok := v.cache[key]; ok && now.Before(e.exp) {
		v.mu.Unlock()
		return e.u, nil
	}
	v.mu.Unlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(v.SupabaseURL, "/")+"/auth/v1/user", nil)
	if err != nil {
		return User{}, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("apikey", v.AnonKey)
	c := v.Client
	if c == nil {
		c = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := c.Do(req)
	if err != nil {
		return User{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return User{}, ErrUnauthorized
	}
	if resp.StatusCode != http.StatusOK {
		return User{}, errors.New("auth server returned " + resp.Status)
	}
	var u User
	if err := json.NewDecoder(resp.Body).Decode(&u); err != nil || u.ID == "" {
		return User{}, ErrUnauthorized
	}
	ttl := v.TTL
	if ttl == 0 {
		ttl = time.Minute
	}
	v.mu.Lock()
	if v.cache == nil || len(v.cache) > 10000 {
		v.cache = map[[32]byte]entry{}
	}
	v.cache[key] = entry{u, now.Add(ttl)}
	v.mu.Unlock()
	return u, nil
}
