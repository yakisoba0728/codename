package github

import (
	"time"

	"github.com/codename-dev/codename/internal/platform/secretvalue"
)

type pollIdentity struct{ installation, repository int64 }

type pollToken struct {
	endpoint string
	token    secretvalue.Value
	expires  time.Time
}

func (c *Client) pollToken(key pollIdentity) (*pollToken, secretvalue.Value) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	for scope, cached := range c.pollTokens {
		if !now.Before(cached.expires) {
			cached.token.Destroy()
			delete(c.pollTokens, scope)
		}
	}
	cached, ok := c.pollTokens[key]
	if !ok {
		return nil, secretvalue.Value{}
	}
	token, err := clonePollToken(cached.token)
	if err != nil {
		return nil, secretvalue.Value{}
	}
	return cached, token
}

func clonePollToken(token secretvalue.Value) (secretvalue.Value, error) {
	var copy secretvalue.Value
	err := token.Reveal(func(plaintext []byte) error {
		copy = secretvalue.New(plaintext)
		return nil
	})
	return copy, err
}

func (c *Client) cachePollToken(key pollIdentity, endpoint string, token secretvalue.Value, expires time.Time) {
	expires = minTime(expires.Add(-15*time.Second), time.Now().Add(5*time.Minute))
	if !time.Now().Before(expires) {
		return
	}
	clone, err := clonePollToken(token)
	if err != nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	previous, exists := c.pollTokens[key]
	if !exists && len(c.pollTokens) >= 256 {
		clone.Destroy()
		return
	}
	if exists {
		previous.token.Destroy()
	}
	c.pollTokens[key] = &pollToken{endpoint: endpoint, token: clone, expires: expires}
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func (c *Client) evictPollToken(key pollIdentity, used *pollToken) {
	c.mu.Lock()
	defer c.mu.Unlock()
	// Separate issuances can have identical expiration timestamps.
	if c.pollTokens[key] == used {
		used.token.Destroy()
		delete(c.pollTokens, key)
	}
}
