// Package auth hashes passwords, makes the tokens behind sessions, invites
// and the setup link, and checks nicks and passwords people choose.
package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// Params are argon2id's costs.
type Params struct {
	Memory  uint32 // KiB
	Time    uint32
	Threads uint8
}

// Default costs: 64 MiB and two passes, about 100 ms on a small ARM server.
var Default = Params{Memory: 64 * 1024, Time: 2, Threads: 2}

// At most two hashes at a time, so a burst of sign-ins can't take
// 64 MiB each at once.
var slots = make(chan struct{}, 2)

const (
	saltLen = 16
	keyLen  = 32
)

// HashPassword returns pw's argon2id hash as a PHC string:
// $argon2id$v=19$m=65536,t=2,p=2$<salt>$<hash>.
func HashPassword(pw string) (string, error) {
	return hashWith(pw, Default)
}

func hashWith(pw string, p Params) (string, error) {
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := derive(pw, salt, p, keyLen)
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, p.Memory, p.Time, p.Threads, b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

func derive(pw string, salt []byte, p Params, n uint32) []byte {
	slots <- struct{}{}
	defer func() { <-slots }()
	return argon2.IDKey([]byte(pw), salt, p.Time, p.Memory, p.Threads, n)
}

var errPHC = errors.New("not an argon2id hash")

// CheckPassword reports whether pw matches the PHC hash, and whether the
// hash should be redone because Default's costs changed since.
func CheckPassword(hash, pw string) (ok, stale bool, err error) {
	parts := strings.Split(hash, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false, false, errPHC
	}
	var v int
	var p Params
	if _, err := fmt.Sscanf(parts[2], "v=%d", &v); err != nil || v != argon2.Version {
		return false, false, errPHC
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &p.Memory, &p.Time, &p.Threads); err != nil {
		return false, false, errPHC
	}
	b64 := base64.RawStdEncoding
	salt, err1 := b64.DecodeString(parts[4])
	want, err2 := b64.DecodeString(parts[5])
	if err1 != nil || err2 != nil || len(want) == 0 || p.Memory > 1<<21 || p.Time > 16 || p.Threads == 0 {
		return false, false, errPHC
	}
	got := derive(pw, salt, p, uint32(len(want)))
	ok = subtle.ConstantTimeCompare(got, want) == 1
	return ok, ok && p != Default, nil
}

// dummy is checked against when the nick is unknown, so the answer takes
// as long as for a wrong password.
var dummy, _ = HashPassword("twtxter-web: no such account")

// Waste spends as long as a real check, for a nick with no account.
func Waste(pw string) { _, _, _ = CheckPassword(dummy, pw) }

// NewToken returns a random token for a cookie or a link, and the hash the
// database keeps of it.
func NewToken() (token string, hash []byte) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand doesn't fail on supported platforms
	}
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, HashToken(token)
}

var codeEnc = base32.NewEncoding("abcdefghijkmnpqrstuvwxyz23456789").WithPadding(base32.NoPadding)

// NewInviteCode returns a random invite code, easy to read aloud (no 0/o
// or 1/l), and its hash.
func NewInviteCode() (code string, hash []byte) {
	b := make([]byte, 15)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	code = codeEnc.EncodeToString(b)
	return code, HashToken(code)
}

// NewUserCode returns the short code an app shows while it waits to be
// connected, "WXYZ-2345": typed or compared, and good for minutes only.
func NewUserCode() string {
	b := make([]byte, 5)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	c := strings.ToUpper(codeEnc.EncodeToString(b))
	return c[:4] + "-" + c[4:]
}

// CleanUserCode is a code as NewUserCode writes it, however it was typed:
// in lower case, without its dash, with spaces around it.
func CleanUserCode(code string) string {
	c := strings.Map(func(r rune) rune {
		if r == '-' || r == ' ' {
			return -1
		}
		return r
	}, strings.ToUpper(strings.TrimSpace(code)))
	if len(c) != 8 {
		return c
	}
	return c[:4] + "-" + c[4:]
}

// HashToken is what the database keeps of a token or code.
func HashToken(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// Hint is a problem with what someone typed, worded for them: the web
// client shows it under the field.
type Hint string

func (h Hint) Error() string { return string(h) }

// Hints for nicks and passwords.
const (
	ErrNickFormat Hint = "Use 2 to 32 lowercase letters, digits, - or _, starting with a letter."
	ErrPassShort  Hint = "Use at least 10 characters."
	ErrPassLong   Hint = "Use at most 256 characters."
)

// Password lengths, in characters.
const (
	MinPassword = 10
	MaxPassword = 256
)

var nickRE = regexp.MustCompile(`^[a-z][a-z0-9_-]{1,31}$`)

// NormalizeNick lowercases a nick and checks it. A nick is in its feed's
// URL, so it can't change later.
func NormalizeNick(nick string) (string, error) {
	n := strings.ToLower(strings.TrimSpace(nick))
	if !nickRE.MatchString(n) {
		return n, ErrNickFormat
	}
	return n, nil
}

// CheckNewPassword checks a password someone chooses. Length is the only
// rule: long passphrases beat clever ones.
func CheckNewPassword(pw string) error {
	switch n := utf8.RuneCountInString(pw); {
	case n < MinPassword:
		return ErrPassShort
	case n > MaxPassword:
		return ErrPassLong
	}
	return nil
}
