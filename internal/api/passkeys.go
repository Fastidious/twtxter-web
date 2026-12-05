package api

import "encoding/json"

// PasskeyOptions starts a passkey ceremony: adding one (POST
// /api/passkeys/register) or signing in with one (POST
// /api/passkeys/login). Options are WebAuthn's, for
// navigator.credentials.create or .get, binary fields in base64url.
type PasskeyOptions struct {
	Ceremony string          `json:"ceremony"`
	Options  json.RawMessage `json:"options" tstype:"unknown"`
}

// PasskeyCredential finishes a ceremony: adding the passkey (POST
// /api/passkeys) or signing in (POST /api/passkeys/login/finish, which
// answers with the Session). Credential is the browser's, binary fields
// in base64url. Name describes the device; the pod prefers the passkey
// provider's name when it knows it. Errors: 400 ceremony_expired, 409
// passkey_exists, 422 bad_passkey; signing in, 401 bad_passkey.
type PasskeyCredential struct {
	Ceremony   string          `json:"ceremony"`
	Name       string          `json:"name,omitempty"`
	Credential json.RawMessage `json:"credential" tstype:"unknown"`
}

// Passkey is one of a person's passkeys (GET /api/passkeys; DELETE
// /api/passkeys/{id}).
type Passkey struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	CreatedAt int64  `json:"createdAt"`
	UsedAt    int64  `json:"usedAt,omitempty"`
}
