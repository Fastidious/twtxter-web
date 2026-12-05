package server

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter-web/internal/store"
)

// Passkeys: signing in with the device's own lock (Touch ID, Face ID,
// Windows Hello, a phone nearby, a security key) instead of a password.
// They're discoverable, so signing in needs no nick: the passkey says
// whose it is. A password stays: a passkey is another way in.

func (s *Server) passkeyRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/passkeys", s.authed(s.listPasskeys))
	mux.HandleFunc("POST /api/passkeys/register", s.authed(s.beginPasskey))
	mux.HandleFunc("POST /api/passkeys", s.authed(s.addPasskey))
	mux.HandleFunc("DELETE /api/passkeys/{id}", s.authed(s.deletePasskey))
	mux.HandleFunc("POST /api/passkeys/login", s.limited(s.beginPasskeyLogin))
	mux.HandleFunc("POST /api/passkeys/login/finish", s.limited(s.finishPasskeyLogin))
}

// newWebAuthn is the pod's relying party: its host, its origin. Browsers
// refuse passkeys for an IP address, so a pod reached by one has none.
func newWebAuthn(publicURL, name string) *webauthn.WebAuthn {
	u, err := url.Parse(publicURL)
	if err != nil || u.Hostname() == "" || net.ParseIP(u.Hostname()) != nil {
		return nil
	}
	wa, err := webauthn.New(&webauthn.Config{
		RPID:          u.Hostname(),
		RPDisplayName: name,
		RPOrigins:     []string{u.Scheme + "://" + u.Host},
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			ResidentKey:        protocol.ResidentKeyRequirementRequired,
			RequireResidentKey: protocol.ResidentKeyRequired(),
			UserVerification:   protocol.VerificationPreferred,
		},
		AttestationPreference: protocol.PreferNoAttestation,
	})
	if err != nil {
		return nil
	}
	return wa
}

// ceremonies are the passkey ceremonies under way: what the pod asked a
// browser to sign, until it answers or five minutes pass.
type ceremonies struct {
	mu sync.Mutex
	m  map[string]ceremony
}

type ceremony struct {
	data    webauthn.SessionData
	userID  int64 // adding a passkey: whose; signing in: 0
	expires time.Time
}

const (
	ceremonyTTL   = 5 * time.Minute
	maxCeremonies = 1024
)

func (c *ceremonies) put(cer ceremony, now time.Time) string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	id := hex.EncodeToString(b)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]ceremony{}
	}
	for k, v := range c.m {
		if now.After(v.expires) {
			delete(c.m, k)
		}
	}
	// Bounded however many sign-in pages are opened: one goes, at random.
	for k := range c.m {
		if len(c.m) < maxCeremonies {
			break
		}
		delete(c.m, k)
	}
	c.m[id] = cer
	return id
}

func (c *ceremonies) take(id string, now time.Time) (ceremony, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	cer, ok := c.m[id]
	delete(c.m, id)
	return cer, ok && now.Before(cer.expires)
}

// passkeyUser is a person as WebAuthn sees them: their handle is their
// account's number, which says nothing about them.
type passkeyUser struct {
	u     store.User
	creds []webauthn.Credential
}

func userHandle(id int64) []byte { return binary.BigEndian.AppendUint64(nil, uint64(id)) }

func (p passkeyUser) WebAuthnID() []byte                         { return userHandle(p.u.ID) }
func (p passkeyUser) WebAuthnName() string                       { return p.u.Nick }
func (p passkeyUser) WebAuthnDisplayName() string                { return p.u.Nick }
func (p passkeyUser) WebAuthnCredentials() []webauthn.Credential { return p.creds }

func (s *Server) passkeyUser(ctx context.Context, u store.User) (passkeyUser, []store.Passkey, error) {
	keys, err := s.st.Passkeys(ctx, u.ID)
	if err != nil {
		return passkeyUser{}, nil, err
	}
	pu := passkeyUser{u: u}
	for _, k := range keys {
		var c webauthn.Credential
		if err := json.Unmarshal(k.Credential, &c); err == nil {
			pu.creds = append(pu.creds, c)
		}
	}
	return pu, keys, nil
}

// noPasskeys answers that this pod can't do passkeys, if it can't.
func (s *Server) noPasskeys(w http.ResponseWriter) bool {
	if s.webauthn != nil {
		return false
	}
	s.problem(w, http.StatusNotImplemented, "passkeys_unavailable", "Passkeys need the pod to have a domain name", "")
	return true
}

func (s *Server) listPasskeys(w http.ResponseWriter, r *http.Request) {
	keys, err := s.st.Passkeys(r.Context(), viewer(r).ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := []api.Passkey{}
	for _, k := range keys {
		out = append(out, api.Passkey{ID: k.ID, Name: k.Name, CreatedAt: k.CreatedAt, UsedAt: k.UsedAt})
	}
	s.json(w, http.StatusOK, out)
}

func (s *Server) beginPasskey(w http.ResponseWriter, r *http.Request) {
	if s.noPasskeys(w) {
		return
	}
	u := viewer(r)
	pu, _, err := s.passkeyUser(r.Context(), *u)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	// Not twice on the same authenticator.
	var exclude []protocol.CredentialDescriptor
	for _, c := range pu.creds {
		exclude = append(exclude, c.Descriptor())
	}
	creation, data, err := s.webauthn.BeginRegistration(pu, webauthn.WithExclusions(exclude),
		webauthn.WithResidentKeyRequirement(protocol.ResidentKeyRequirementRequired))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.answerCeremony(w, r, creation, ceremony{data: *data, userID: u.ID})
}

func (s *Server) answerCeremony(w http.ResponseWriter, r *http.Request, options any, cer ceremony) {
	b, err := json.Marshal(options)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	cer.expires = s.now().Add(ceremonyTTL)
	s.json(w, http.StatusOK, api.PasskeyOptions{Ceremony: s.ceremonies.put(cer, s.now()), Options: b})
}

func (s *Server) addPasskey(w http.ResponseWriter, r *http.Request) {
	if s.noPasskeys(w) {
		return
	}
	var in api.PasskeyCredential
	if !s.decode(w, r, &in) {
		return
	}
	ctx := r.Context()
	u := viewer(r)
	cer, ok := s.ceremonies.take(in.Ceremony, s.now())
	if !ok || cer.userID != u.ID {
		s.problem(w, http.StatusBadRequest, "ceremony_expired", "That took too long", "Try adding the passkey again.")
		return
	}
	parsed, err := protocol.ParseCredentialCreationResponseBytes(in.Credential)
	if err != nil {
		s.problem(w, http.StatusUnprocessableEntity, "bad_passkey", "The browser's passkey couldn't be read", "")
		return
	}
	pu, _, err := s.passkeyUser(ctx, *u)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	cred, err := s.webauthn.CreateCredential(pu, cer.data, parsed)
	if err != nil {
		s.log.Info("passkey refused", "user", u.Nick, "err", err)
		s.problem(w, http.StatusUnprocessableEntity, "bad_passkey", "That passkey didn't check out", "Try adding it again.")
		return
	}
	b, err := json.Marshal(cred)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	k := store.Passkey{UserID: u.ID, CredentialID: cred.ID, Name: passkeyName(cred.Authenticator.AAGUID, in.Name), Credential: b, CreatedAt: s.now().UnixMilli()}
	switch err := s.st.PutPasskey(ctx, &k); {
	case errors.Is(err, store.ErrPasskeyExists):
		s.problem(w, http.StatusConflict, "passkey_exists", "That passkey is already added", "")
		return
	case err != nil:
		s.fail(w, r, err)
		return
	}
	s.json(w, http.StatusCreated, api.Passkey{ID: k.ID, Name: k.Name, CreatedAt: k.CreatedAt})
}

func (s *Server) deletePasskey(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err == nil {
		err = s.st.DeletePasskey(r.Context(), viewer(r).ID, id)
	}
	if err != nil && (errors.Is(err, store.ErrNotFound) || errors.Is(err, strconv.ErrSyntax)) {
		s.problem(w, http.StatusNotFound, "not_found", "No such passkey", "")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) beginPasskeyLogin(w http.ResponseWriter, r *http.Request) {
	if s.noPasskeys(w) {
		return
	}
	assertion, data, err := s.webauthn.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationPreferred))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.answerCeremony(w, r, assertion, ceremony{data: *data})
}

func (s *Server) finishPasskeyLogin(w http.ResponseWriter, r *http.Request) {
	if s.noPasskeys(w) {
		return
	}
	var in api.PasskeyCredential
	if !s.decode(w, r, &in) {
		return
	}
	ctx := r.Context()
	cer, ok := s.ceremonies.take(in.Ceremony, s.now())
	if !ok || cer.userID != 0 {
		s.problem(w, http.StatusBadRequest, "ceremony_expired", "That took too long", "Try signing in again.")
		return
	}
	bad := func() {
		s.problem(w, http.StatusUnauthorized, "bad_passkey", "Not signed in", "That passkey isn't one for an account here. Sign in with your password.")
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(in.Credential)
	if err != nil {
		bad()
		return
	}
	user, cred, err := s.webauthn.ValidatePasskeyLogin(func(_, handle []byte) (webauthn.User, error) {
		if len(handle) != 8 {
			return nil, errors.New("not one of ours")
		}
		u, err := s.st.UserByID(ctx, int64(binary.BigEndian.Uint64(handle)))
		if err != nil {
			return nil, err
		}
		if u.Disabled {
			return nil, errors.New("account disabled")
		}
		pu, _, err := s.passkeyUser(ctx, u)
		return pu, err
	}, cer.data, parsed)
	if err != nil {
		s.log.Info("passkey sign-in refused", "err", err)
		bad()
		return
	}
	pu := user.(passkeyUser)
	if b, err := json.Marshal(cred); err == nil {
		_ = s.st.UsePasskey(ctx, cred.ID, b, s.now().UnixMilli())
	}
	s.signedIn(w, r, pu.u)
}

// passkeyName is what a passkey is called in settings: its provider, when
// the pod knows it by its AAGUID, else what the browser said it was.
func passkeyName(aaguid []byte, given string) string {
	if len(aaguid) == 16 {
		id := hex.EncodeToString(aaguid)
		id = id[:8] + "-" + id[8:12] + "-" + id[12:16] + "-" + id[16:20] + "-" + id[20:]
		if n, ok := passkeyProviders[id]; ok {
			return n
		}
	}
	if given = cut(given, 60); given != "" {
		return given
	}
	return "Passkey"
}

// passkeyProviders are the passkey managers people use most, by AAGUID.
var passkeyProviders = map[string]string{
	"fbfc3007-154e-4ecc-8c0b-6e020557d7bd": "iCloud Keychain",
	"dd4ec289-e01d-41c9-bb89-70fa845d4bf2": "iCloud Keychain",
	"ea9b8d66-4d01-1d21-3ce4-b6b48cb575d4": "Google Password Manager",
	"adce0002-35bc-c60a-648b-0b25f1f05503": "Chrome on Mac",
	"08987058-cadc-4b81-b6e1-30de50dcbe96": "Windows Hello",
	"9ddd1817-af5a-4672-a2b9-3e3dd95000a9": "Windows Hello",
	"6028b017-b1d4-4c02-b4b3-afcdafc96bb2": "Windows Hello",
	"bada5566-a7aa-401f-bd96-45619a55120d": "1Password",
	"d548826e-79b4-db40-a3d8-11116f7e8349": "Bitwarden",
	"531126d6-e717-415c-9320-3d9aa6981239": "Dashlane",
	"b84e4048-15dc-4dd0-8640-f4f60813c8af": "NordPass",
	"50726f74-6f6e-5061-7373-50726f746f6e": "Proton Pass",
	"0ea242b4-43c4-4a1b-8b17-dd6d0b6baec6": "Keeper",
	"fdb141b2-5d84-443e-8a35-4698c205a502": "KeePassXC",
	"53414d53-554e-4700-0000-000000000000": "Samsung Pass",
}
