// Package passkey provides an in-memory software authenticator for offline
// ceremony tests. No device, account, network or persistent key is involved.
package passkey

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"testing"

	"github.com/go-webauthn/webauthn/protocol/webauthncbor"
)

type Device struct {
	key         *ecdsa.PrivateKey
	id          [32]byte
	Present     bool
	Verified    bool
	CrossOrigin bool
}

type Response struct {
	CredentialID      string `json:"credentialId"`
	ClientDataJSON    string `json:"clientDataJSON"`
	AuthenticatorData string `json:"authenticatorData,omitempty"`
	Signature         string `json:"signature,omitempty"`
	AttestationObject string `json:"attestationObject,omitempty"`
	UserHandle        string `json:"userHandle,omitempty"`
}

func New(t testing.TB) *Device {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	device := &Device{key: key, Present: true, Verified: true}
	rand.Read(device.id[:])
	return device
}

func (d *Device) ID() string { return encode(d.id[:]) }

func encode(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func (d *Device) client(t testing.TB, ceremony, origin, challenge string) []byte {
	t.Helper()
	data, err := json.Marshal(map[string]any{"type": ceremony, "origin": origin,
		"challenge": challenge, "crossOrigin": d.CrossOrigin})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func (d *Device) authData(rp string, flags byte, counter uint32) []byte {
	hash := sha256.Sum256([]byte(rp))
	if d.Present {
		flags |= 1
	}
	if d.Verified {
		flags |= 4
	}
	return binary.BigEndian.AppendUint32(append(hash[:], flags), counter)
}

func (d *Device) publicKey(t testing.TB) []byte {
	t.Helper()
	public, err := d.key.PublicKey.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	// COSE EC2 / ES256 / P-256, AT flag and a zero AAGUID for none attestation.
	cose, err := webauthncbor.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: public[1:33], -3: public[33:]})
	if err != nil {
		t.Fatal(err)
	}
	return cose
}

// PublicRecord seeds an already enrolled authenticator for HTTP tests.
func (d *Device) PublicRecord(t testing.TB) []byte {
	t.Helper()
	data, err := json.Marshal(map[string]any{"id": d.id[:], "publicKey": d.publicKey(t),
		"flags": map[string]bool{"userPresent": true, "userVerified": true}})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func (d *Device) Create(t testing.TB, origin, rp, challenge string) Response {
	t.Helper()
	cose := d.publicKey(t)
	data := append(d.authData(rp, 0x40, 0), make([]byte, 16)...)
	data = binary.BigEndian.AppendUint16(data, 32)
	data = append(data, d.id[:]...)
	attestation, err := webauthncbor.Marshal(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": append(data, cose...)})
	if err != nil {
		t.Fatal(err)
	}
	return Response{CredentialID: d.ID(), ClientDataJSON: encode(d.client(t, "webauthn.create", origin, challenge)),
		AttestationObject: encode(attestation)}
}

func (d *Device) Get(t testing.TB, origin, rp, challenge, handle string, counter uint32) Response {
	t.Helper()
	client := d.client(t, "webauthn.get", origin, challenge)
	data := d.authData(rp, 0, counter)
	clientHash := sha256.Sum256(client)
	digest := sha256.Sum256(append(data, clientHash[:]...))
	signature, err := ecdsa.SignASN1(rand.Reader, d.key, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return Response{CredentialID: d.ID(), ClientDataJSON: encode(client), AuthenticatorData: encode(data),
		Signature: encode(signature), UserHandle: handle}
}
