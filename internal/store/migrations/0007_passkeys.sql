-- Passkeys: WebAuthn credentials people sign in with, besides their
-- password. credential is go-webauthn's Credential as JSON (public key,
-- sign count, flags, transports, authenticator).
CREATE TABLE passkeys (
	id INTEGER PRIMARY KEY,
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	credential_id BLOB NOT NULL UNIQUE,
	name TEXT NOT NULL,
	credential TEXT NOT NULL,
	created_at INTEGER NOT NULL,
	used_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX passkeys_user ON passkeys(user_id);
