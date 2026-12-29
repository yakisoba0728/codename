// Package mcpoauth signs short-lived test-only access tokens in memory.
package mcpoauth

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	URL     = "https://issuer.example.test/tenant"
	Subject = "synthetic-user"
	Client  = "test-client"
	ID      = "synthetic-jti"
)

type Issuer struct {
	key       *rsa.PrivateKey
	PublicKey string
}

func New(t testing.TB) *Issuer {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	return &Issuer{key: key, PublicKey: string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))}
}

func (i *Issuer) Config(t testing.TB, org, user, grant string, actions ...string) []byte {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"issuer": URL, "keyId": "test", "publicKey": i.PublicKey,
		"bindings": []any{map[string]any{
			"subject": Subject, "clientId": Client, "orgId": org, "userId": user, "grantId": grant, "operations": actions,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func (i *Issuer) Token(t testing.TB, origin, scope string, edit ...func(header, claims map[string]any)) string {
	t.Helper()
	now := time.Now().UTC()
	claims := jwt.MapClaims{
		"iss": URL, "aud": origin + "/mcp", "sub": Subject, "client_id": Client,
		"exp": now.Add(2 * time.Minute).Unix(), "iat": now.Unix(), "nbf": now.Unix(),
		"scope": scope, "jti": ID,
	}
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	token.Header["kid"], token.Header["typ"] = "test", "at+jwt"
	for _, mutate := range edit {
		mutate(token.Header, claims)
	}
	raw, err := token.SignedString(i.key)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
