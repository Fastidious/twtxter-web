package auth

import (
	"strings"
	"testing"
)

func TestPassword(t *testing.T) {
	h, err := HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$m=65536,t=2,p=2$") {
		t.Errorf("hash = %s", h)
	}
	if ok, stale, err := CheckPassword(h, "correct horse battery"); !ok || stale || err != nil {
		t.Errorf("right password: ok=%v stale=%v err=%v", ok, stale, err)
	}
	if ok, _, _ := CheckPassword(h, "correct horse batterY"); ok {
		t.Error("wrong password accepted")
	}
	// Hashes made with other costs still check, and ask to be redone.
	old, _ := hashWith("pw", Params{Memory: 1024, Time: 1, Threads: 1})
	if ok, stale, _ := CheckPassword(old, "pw"); !ok || !stale {
		t.Errorf("old costs: ok=%v stale=%v", ok, stale)
	}
	for _, bad := range []string{"", "$2a$10$abc", "$argon2id$v=19$m=999999999,t=1,p=1$AAAA$AAAA", "$argon2id$v=19$m=64,t=1,p=0$AAAA$AAAA"} {
		if ok, _, err := CheckPassword(bad, "pw"); ok || err == nil {
			t.Errorf("CheckPassword(%q) = %v, %v", bad, ok, err)
		}
	}
}

func TestTokens(t *testing.T) {
	a, ha := NewToken()
	b, _ := NewToken()
	if a == b || len(a) != 43 || string(HashToken(a)) != string(ha) {
		t.Errorf("tokens %q %q", a, b)
	}
	code, hc := NewInviteCode()
	if len(code) != 24 || strings.ContainsAny(code, "01lo") || string(HashToken(code)) != string(hc) {
		t.Errorf("invite code %q", code)
	}
}

func TestNick(t *testing.T) {
	for in, want := range map[string]string{"Ada": "ada", " bob_2 ": "bob_2", "x-y": "x-y"} {
		if got, err := NormalizeNick(in); got != want || err != nil {
			t.Errorf("NormalizeNick(%q) = %q, %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "a", "2pac", "_x", "ada!", "ad a", strings.Repeat("a", 33), "çé"} {
		if _, err := NormalizeNick(bad); err != ErrNickFormat {
			t.Errorf("NormalizeNick(%q) accepted", bad)
		}
	}
	if CheckNewPassword("123456789") != ErrPassShort || CheckNewPassword("ünïcødé pw") != nil || CheckNewPassword(strings.Repeat("x", 257)) != ErrPassLong {
		t.Error("password length rules")
	}
}

func TestUserCode(t *testing.T) {
	c := NewUserCode()
	if len(c) != 9 || c[4] != '-' || c != strings.ToUpper(c) {
		t.Errorf("code %q", c)
	}
	for _, typed := range []string{c, strings.ToLower(c), " " + c + " ", strings.ReplaceAll(c, "-", ""), strings.ReplaceAll(c, "-", " ")} {
		if got := CleanUserCode(typed); got != c {
			t.Errorf("CleanUserCode(%q) = %q, want %q", typed, got, c)
		}
	}
}
