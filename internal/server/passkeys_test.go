package server

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"testing"
	"time"

	"github.com/fxamacker/cbor/v2"

	"git.mills.io/fastidious/twtxter-web/internal/api"
)

var b64 = base64.RawURLEncoding

// softKey is a passkey in software: what Touch ID or a phone does when a
// browser asks it to create a credential or sign in.
type softKey struct {
	t      *testing.T
	priv   *ecdsa.PrivateKey
	id     []byte
	handle []byte
	count  uint32
	origin string
}

func newSoftKey(t *testing.T, origin string) *softKey {
	k := &softKey{t: t, id: make([]byte, 32), origin: origin}
	k.priv, _ = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	_, _ = rand.Read(k.id)
	return k
}

type publicKeyOptions struct {
	PublicKey struct {
		Challenge string `json:"challenge"`
		RPID      string `json:"rpId"`
		RP        struct {
			ID string `json:"id"`
		} `json:"rp"`
		User struct {
			ID string `json:"id"`
		} `json:"user"`
		ExcludeCredentials []struct {
			ID string `json:"id"`
		} `json:"excludeCredentials"`
		AuthenticatorSelection struct {
			ResidentKey string `json:"residentKey"`
		} `json:"authenticatorSelection"`
	} `json:"publicKey"`
}

func (k *softKey) clientData(typ, challenge string) []byte {
	b, _ := json.Marshal(map[string]any{"type": typ, "challenge": challenge, "origin": k.origin, "crossOrigin": false})
	return b
}

// create answers navigator.credentials.create: a new key, attested "none",
// from iCloud Keychain's AAGUID.
func (k *softKey) create(o publicKeyOptions) json.RawMessage {
	k.handle, _ = b64.DecodeString(o.PublicKey.User.ID)
	cd := k.clientData("webauthn.create", o.PublicKey.Challenge)
	rp := sha256.Sum256([]byte(o.PublicKey.RP.ID))
	x, y := make([]byte, 32), make([]byte, 32)
	k.priv.X.FillBytes(x)
	k.priv.Y.FillBytes(y)
	cose, _ := cbor.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: x, -3: y})
	aaguid := []byte{0xfb, 0xfc, 0x30, 0x07, 0x15, 0x4e, 0x4e, 0xcc, 0x8c, 0x0b, 0x6e, 0x02, 0x05, 0x57, 0xd7, 0xbd}
	auth := append(rp[:], 0x45) // user present, verified, attested data
	auth = binary.BigEndian.AppendUint32(auth, k.count)
	auth = append(auth, aaguid...)
	auth = binary.BigEndian.AppendUint16(auth, uint16(len(k.id)))
	auth = append(append(auth, k.id...), cose...)
	att, _ := cbor.Marshal(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": auth})
	b, _ := json.Marshal(map[string]any{
		"id": b64.EncodeToString(k.id), "rawId": b64.EncodeToString(k.id), "type": "public-key",
		"response":               map[string]any{"clientDataJSON": b64.EncodeToString(cd), "attestationObject": b64.EncodeToString(att), "transports": []string{"internal"}},
		"clientExtensionResults": map[string]any{}, "authenticatorAttachment": "platform",
	})
	return b
}

// get answers navigator.credentials.get: signs in, saying whose it is.
func (k *softKey) get(o publicKeyOptions, rpID string) json.RawMessage {
	cd := k.clientData("webauthn.get", o.PublicKey.Challenge)
	rp := sha256.Sum256([]byte(rpID))
	k.count++
	auth := binary.BigEndian.AppendUint32(append(rp[:], 0x05), k.count)
	sum := sha256.Sum256(cd)
	digest := sha256.Sum256(append(append([]byte{}, auth...), sum[:]...))
	sig, _ := ecdsa.SignASN1(rand.Reader, k.priv, digest[:])
	b, _ := json.Marshal(map[string]any{
		"id": b64.EncodeToString(k.id), "rawId": b64.EncodeToString(k.id), "type": "public-key",
		"response": map[string]any{
			"clientDataJSON": b64.EncodeToString(cd), "authenticatorData": b64.EncodeToString(auth),
			"signature": b64.EncodeToString(sig), "userHandle": b64.EncodeToString(k.handle),
		},
		"clientExtensionResults": map[string]any{},
	})
	return b
}

func options(t *testing.T, po api.PasskeyOptions) publicKeyOptions {
	var o publicKeyOptions
	if err := json.Unmarshal(po.Options, &o); err != nil {
		t.Fatalf("options: %v", err)
	}
	return o
}

// A passkey added in settings signs its person in, without a nick, and
// nothing else does.
func TestPasskeys(t *testing.T) {
	p, _, clk, people := syncPod(t)
	ada := people["ada"]
	if s := ada.session(); !s.Pod.Passkeys {
		t.Fatal("a pod with a domain name offers no passkeys")
	}
	if newWebAuthn("http://127.0.0.1:8080", "x") != nil {
		t.Error("passkeys for a pod reached by its IP address")
	}

	// Added: named for its provider, the pod knows it.
	var po api.PasskeyOptions
	if code, prob := ada.do("POST", "/api/passkeys/register", nil, &po); code != 200 {
		t.Fatalf("register: %d %v", code, prob)
	}
	o := options(t, po)
	if o.PublicKey.RP.ID != "pod.test" || o.PublicKey.AuthenticatorSelection.ResidentKey != "required" || o.PublicKey.User.ID != b64.EncodeToString(userHandle(p.userID("ada"))) {
		t.Fatalf("creation options: %+v", o.PublicKey)
	}
	key := newSoftKey(t, "http://pod.test")
	cred := key.create(o)
	var pk api.Passkey
	if code, prob := ada.do("POST", "/api/passkeys", api.PasskeyCredential{Ceremony: po.Ceremony, Name: "Safari on Mac", Credential: cred}, &pk); code != 201 || pk.Name != "iCloud Keychain" {
		t.Fatalf("add: %d %v %+v", code, prob, pk)
	}
	// Each ceremony answers once.
	if code, prob := ada.do("POST", "/api/passkeys", api.PasskeyCredential{Ceremony: po.Ceremony, Credential: cred}, nil); code != 400 || prob.Code != "ceremony_expired" {
		t.Errorf("a ceremony twice: %d %v", code, prob)
	}
	// Not twice on one authenticator: the browser is told to skip it, and
	// the pod refuses it anyway.
	ada.do("POST", "/api/passkeys/register", nil, &po)
	o = options(t, po)
	if len(o.PublicKey.ExcludeCredentials) != 1 || o.PublicKey.ExcludeCredentials[0].ID != b64.EncodeToString(key.id) {
		t.Errorf("exclusions: %+v", o.PublicKey.ExcludeCredentials)
	}
	if code, prob := ada.do("POST", "/api/passkeys", api.PasskeyCredential{Ceremony: po.Ceremony, Credential: key.create(o)}, nil); code != 409 || prob.Code != "passkey_exists" {
		t.Errorf("the same passkey again: %d %v", code, prob)
	}
	var list []api.Passkey
	if ada.do("GET", "/api/passkeys", nil, &list); len(list) != 1 || list[0].ID != pk.ID {
		t.Fatalf("passkeys: %+v", list)
	}

	signIn := func(k *softKey, wait time.Duration) (int, api.Problem, *browser) {
		clk.add(30 * time.Second) // past the sign-in rate limit
		b := p.browser()
		var po api.PasskeyOptions
		if code, prob := b.do("POST", "/api/passkeys/login", nil, &po); code != 200 {
			t.Fatalf("login options: %d %v", code, prob)
		}
		o := options(t, po)
		if o.PublicKey.RPID != "pod.test" {
			t.Errorf("request options: %+v", o.PublicKey)
		}
		clk.add(wait)
		code, prob := b.do("POST", "/api/passkeys/login/finish", api.PasskeyCredential{Ceremony: po.Ceremony, Credential: k.get(o, "pod.test")}, nil)
		return code, prob, b
	}

	// Signed in by the passkey alone.
	code, prob, b := signIn(key, 0)
	if code != 200 {
		t.Fatalf("sign in: %d %v", code, prob)
	}
	if s := b.session(); s.User == nil || s.User.Nick != "ada" {
		t.Fatalf("signed in as %+v", s.User)
	}
	if ada.do("GET", "/api/passkeys", nil, &list); list[0].UsedAt == 0 {
		t.Error("the passkey's use isn't noted")
	}

	// What doesn't sign in: another site's answer, a forged signature, a
	// slow answer.
	phish := *key
	phish.origin = "http://pod.test.evil.example"
	if code, prob, _ := signIn(&phish, 0); code != 401 || prob.Code != "bad_passkey" {
		t.Errorf("another origin: %d %v", code, prob)
	}
	forged := newSoftKey(t, "http://pod.test")
	forged.id, forged.handle = key.id, key.handle
	if code, prob, _ := signIn(forged, 0); code != 401 {
		t.Errorf("a forged signature: %d %v", code, prob)
	}
	if code, prob, _ := signIn(key, 6*time.Minute); code != 400 || prob.Code != "ceremony_expired" {
		t.Errorf("after six minutes: %d %v", code, prob)
	}

	// Removed: it signs in no more.
	if code, _ := ada.do("DELETE", "/api/passkeys/"+itoa(pk.ID), nil, nil); code != 204 {
		t.Fatalf("delete: %d", code)
	}
	if code, _ := ada.do("DELETE", "/api/passkeys/"+itoa(pk.ID), nil, nil); code != 404 {
		t.Errorf("delete twice: %d", code)
	}
	if code, _, _ := signIn(key, 0); code != 401 {
		t.Errorf("a removed passkey: %d", code)
	}
}
