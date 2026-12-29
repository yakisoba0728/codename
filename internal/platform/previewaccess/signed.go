package previewaccess

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	json "encoding/json/v2"
	"strings"
	"time"
)

const (
	ticketDomain = "codename.agent.v1/preview-access/1\x00"
	stateDomain  = "codename.agent.v1/preview-revocations/1\x00"
)

type SigningKey interface {
	PublicKey() [ed25519.PublicKeySize]byte
	Sign([]byte) ([]byte, error)
}

var compact = base64.RawURLEncoding.Strict()

func seal(domain string, value any, key SigningKey, limit int) (string, error) {
	payload, err := json.Marshal(value, json.Deterministic(true))
	if err != nil || key == nil || len(payload) > limit {
		return "", ErrDenied
	}
	sig, err := key.Sign(append([]byte(domain), payload...))
	if err != nil || len(sig) != ed25519.SignatureSize {
		return "", ErrDenied
	}
	result := compact.EncodeToString(payload) + "." + compact.EncodeToString(sig)
	if len(result) > limit {
		return "", ErrDenied
	}
	return result, nil
}

func open(domain, encoded string, key ed25519.PublicKey, limit int, out any) error {
	if len(key) != ed25519.PublicKeySize || len(encoded) > limit || strings.ContainsAny(encoded, "\r\n") {
		return ErrDenied
	}
	left, right, ok := strings.Cut(encoded, ".")
	if !ok || len(right) != compact.EncodedLen(ed25519.SignatureSize) {
		return ErrDenied
	}
	raw, err := compact.DecodeString(left)
	if err != nil {
		return ErrDenied
	}
	sig, err := compact.DecodeString(right)
	if err != nil || !ed25519.Verify(key, append([]byte(domain), raw...), sig) ||
		json.Unmarshal(raw, out, json.RejectUnknownMembers(true)) != nil {
		return ErrDenied
	}
	canonical, err := json.Marshal(out, json.Deterministic(true))
	if err != nil || !bytes.Equal(raw, canonical) {
		return ErrDenied
	}
	return nil
}

func SignTicket(t Ticket, key SigningKey) (string, error) {
	if !t.Valid() {
		return "", ErrDenied
	}
	return seal(ticketDomain, t, key, MaxTicket)
}

func VerifyTicket(encoded string, key ed25519.PublicKey, now time.Time) (Ticket, error) {
	var t Ticket
	if open(ticketDomain, encoded, key, MaxTicket, &t) != nil || !t.Valid() ||
		t.Issued > now.Add(5*time.Second).UnixMicro() || now.UnixMicro() >= t.ExchangeBefore {
		return Ticket{}, ErrDenied
	}
	return t, nil
}

type signedState struct {
	State  State  `json:"state"`
	Digest string `json:"revocationDigest"`
}

func (s State) digest() string {
	digest := s.Floor().Digest
	return hex.EncodeToString(digest[:])
}

func SignState(s State, key SigningKey) (string, error) {
	if !s.valid() {
		return "", ErrDenied
	}
	return seal(stateDomain, signedState{s, s.digest()}, key, MaxState)
}

func VerifyState(encoded string, key ed25519.PublicKey, now time.Time) (State, error) {
	var msg signedState
	if open(stateDomain, encoded, key, MaxState, &msg) != nil || !msg.State.valid() ||
		msg.Digest != msg.State.digest() || msg.State.Issued > now.Add(5*time.Second).UnixMicro() ||
		!msg.State.Deadline(now).After(now) {
		return State{}, ErrDenied
	}
	return msg.State, nil
}
