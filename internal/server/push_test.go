package server

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"git.mills.io/fastidious/twtxter-web/internal/api"
)

// pushService stands in for a browser maker's push service, and for the
// browser: it holds the subscription's keys and decrypts what arrives.
type pushService struct {
	t    *testing.T
	srv  *httptest.Server
	key  *ecdh.PrivateKey
	auth []byte
	mu   sync.Mutex
	got  []delivery
}

type delivery struct {
	path  string
	n     notification
	vapid map[string]any // the JWT's claims
}

func newPushService(t *testing.T) *pushService {
	ps := &pushService{t: t, auth: make([]byte, 16)}
	ps.key, _ = ecdh.P256().GenerateKey(rand.Reader)
	_, _ = rand.Read(ps.auth)
	ps.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.HasSuffix(r.URL.Path, "/gone") {
			w.WriteHeader(http.StatusGone)
			return
		}
		d := delivery{path: r.URL.Path, vapid: ps.checkVAPID(r)}
		if r.Header.Get("Content-Encoding") != "aes128gcm" || r.Header.Get("TTL") == "" {
			t.Errorf("push headers: %v", r.Header)
		}
		if err := json.Unmarshal(ps.decrypt(body), &d.n); err != nil {
			t.Errorf("payload: %v", err)
		}
		ps.mu.Lock()
		ps.got = append(ps.got, d)
		ps.mu.Unlock()
		w.WriteHeader(http.StatusCreated)
	}))
	t.Cleanup(ps.srv.Close)
	return ps
}

func (ps *pushService) registration(path string) api.PushRegistration {
	b64 := base64.RawURLEncoding.EncodeToString
	return api.PushRegistration{Endpoint: ps.srv.URL + path, Keys: api.PushKeys{P256dh: b64(ps.key.PublicKey().Bytes()), Auth: b64(ps.auth)}}
}

// take returns what arrived since last asked, once the pod has sent it.
func (ps *pushService) take(p *testPod) []delivery {
	p.s.push.sending.Wait()
	ps.mu.Lock()
	defer ps.mu.Unlock()
	out := ps.got
	ps.got = nil
	return out
}

// checkVAPID verifies the request's VAPID signature with the key it names
// and returns the token's claims.
func (ps *pushService) checkVAPID(r *http.Request) map[string]any {
	t := ps.t
	var tok, k string
	for _, part := range strings.Split(strings.TrimPrefix(r.Header.Get("Authorization"), "vapid "), ",") {
		part = strings.TrimSpace(part)
		if v, ok := strings.CutPrefix(part, "t="); ok {
			tok = v
		}
		if v, ok := strings.CutPrefix(part, "k="); ok {
			k = v
		}
	}
	pubBytes, err := base64.RawURLEncoding.DecodeString(k)
	if err != nil {
		t.Errorf("vapid k: %q", k)
		return nil
	}
	pub, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), pubBytes)
	if err != nil {
		t.Errorf("vapid key: %v", err)
		return nil
	}
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		t.Errorf("vapid token: %q", tok)
		return nil
	}
	sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if len(sig) != 64 || !ecdsa.Verify(pub, sum[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Error("the VAPID signature doesn't verify")
	}
	claims := map[string]any{"k": k}
	payload, _ := base64.RawURLEncoding.DecodeString(parts[1])
	_ = json.Unmarshal(payload, &claims)
	return claims
}

// decrypt opens an aes128gcm Web Push message (RFC 8291, RFC 8188).
func (ps *pushService) decrypt(body []byte) []byte {
	t := ps.t
	if len(body) < 21 {
		t.Fatalf("push body of %d bytes", len(body))
	}
	salt, rs, idlen := body[:16], binary.BigEndian.Uint32(body[16:20]), int(body[20])
	asPublic, records := body[21:21+idlen], body[21+idlen:]
	if rs > 4096 || len(records) > int(rs) {
		t.Errorf("record size %d, %d bytes of records", rs, len(records))
	}
	as, err := ecdh.P256().NewPublicKey(asPublic)
	if err != nil {
		t.Fatalf("sender key: %v", err)
	}
	secret, err := ps.key.ECDH(as)
	if err != nil {
		t.Fatal(err)
	}
	info := append(append([]byte("WebPush: info\x00"), ps.key.PublicKey().Bytes()...), asPublic...)
	ikm, _ := hkdf.Key(sha256.New, secret, ps.auth, string(info), 32)
	prk, _ := hkdf.Extract(sha256.New, ikm, salt)
	cek, _ := hkdf.Expand(sha256.New, prk, "Content-Encoding: aes128gcm\x00", 16)
	nonce, _ := hkdf.Expand(sha256.New, prk, "Content-Encoding: nonce\x00", 12)
	block, _ := aes.NewCipher(cek)
	gcm, _ := cipher.NewGCM(block)
	plain, err := gcm.Open(nil, nonce, records, nil)
	if err != nil {
		t.Fatalf("decrypting: %v", err)
	}
	plain = bytes.TrimRight(plain, "\x00")
	if len(plain) == 0 || plain[len(plain)-1] != 2 {
		t.Fatalf("no last-record delimiter")
	}
	return plain[:len(plain)-1]
}

// A mention pushes, encrypted and signed, to the browsers of someone with
// no tab of the app in view; with one in view, it doesn't.
func TestPush(t *testing.T) {
	p, _, clk, people := syncPod(t)
	ada, bob := people["ada"], people["bob"]
	adaURL := "http://pod.test/~ada/twtxt.txt"
	ps := newPushService(t)
	mention := func(text string) api.Twt {
		return bob.post(api.PostRequest{Text: text + " @ada", Picked: map[string]string{"ada": adaURL}})
	}

	var key api.PushKey
	if code, _ := ada.do("GET", "/api/push/key", nil, &key); code != 200 || len(key.Key) != 87 {
		t.Fatalf("push key: %d %q", code, key.Key)
	}
	// Nothing yet: no browser of ada's has notifications on.
	mention("Before")
	if got := ps.take(p); len(got) != 0 {
		t.Fatalf("pushed without a subscription: %+v", got)
	}

	// What isn't a push service, or a browser's keys.
	reg := ps.registration("/push/ada")
	for name, bad := range map[string]api.PushRegistration{
		"metadata":    {Endpoint: "http://169.254.169.254/latest", Keys: reg.Keys},
		"public http": {Endpoint: "http://203.0.113.9/push", Keys: reg.Keys},
		"not a URL":   {Endpoint: "push service", Keys: reg.Keys},
		"short key":   {Endpoint: reg.Endpoint, Keys: api.PushKeys{P256dh: "AAAA", Auth: reg.Keys.Auth}},
		"no auth":     {Endpoint: reg.Endpoint, Keys: api.PushKeys{P256dh: reg.Keys.P256dh}},
	} {
		if code, prob := ada.do("POST", "/api/push/subscriptions", bad, nil); code != 422 || prob.Code != "bad_subscription" {
			t.Errorf("%s: %d %v", name, code, prob)
		}
	}
	if code, prob := ada.do("POST", "/api/push/subscriptions", reg, nil); code != 204 {
		t.Fatalf("subscribe: %d %v", code, prob)
	}
	// What the app's icon should say: ada's unread mentions, as her
	// Mentions tab counts them.
	unread := func(what string, n notification) {
		t.Helper()
		var c api.Counts
		ada.do("GET", "/api/counts", nil, &c)
		if n.Unread == nil || *n.Unread != c.Mentions || c.Mentions == 0 {
			t.Errorf("%s: unread %v, counts %d", what, n.Unread, c.Mentions)
		}
	}

	// A mention, with no tab in view: pushed, signed by the pod's key.
	m := mention("Lunch?")
	got := ps.take(p)
	if len(got) != 1 {
		t.Fatalf("%d pushes for one mention", len(got))
	}
	n := got[0].n
	if n.Title != "bob mentioned you" || !strings.HasPrefix(n.Body, "Lunch? @ada") || n.URL != "/t/"+m.Hash || n.Tag != "twt-"+m.Hash || n.Icon != "/~bob/avatar" {
		t.Errorf("notification: %+v", n)
	}
	unread("mention", n)
	if v := got[0].vapid; v["k"] != key.Key || v["aud"] != ps.srv.URL || v["sub"] != "mailto:http://pod.test" {
		t.Errorf("vapid claims: %v", v)
	}

	// A reply to ada's twt says so.
	hers := ada.post(api.PostRequest{Text: "Anyone up for a walk?"})
	r := bob.post(api.PostRequest{Text: "Me!", ReplyTo: hers.Hash})
	got = ps.take(p)
	if len(got) != 1 || got[0].n.Title != "bob replied" || got[0].n.URL != "/t/"+r.Hash {
		t.Fatalf("reply push: %+v", got)
	}
	unread("reply", got[0].n)

	// A tab in view: she sees it there, so no push.
	if code, prob := ada.do("POST", "/api/presence", api.Presence{Tab: "tab-1", Visible: true}, nil); code != 204 {
		t.Fatalf("presence: %d %v", code, prob)
	}
	mention("In view")
	if got := ps.take(p); len(got) != 0 {
		t.Errorf("pushed while a tab is in view: %+v", got)
	}
	// It goes out of view: pushes again.
	ada.do("POST", "/api/presence", api.Presence{Tab: "tab-1", Visible: false}, nil)
	// She read her mentions somewhere: the next push counts from there.
	if code, prob := ada.do("POST", "/api/read", api.ReadRequest{View: "mentions"}, nil); code >= 300 {
		t.Fatalf("read: %d %v", code, prob)
	}
	mention("Out of view")
	if got := ps.take(p); len(got) != 1 {
		t.Errorf("%d pushes once out of view", len(got))
	} else if u := got[0].n.Unread; u == nil || *u != 1 {
		t.Errorf("unread after reading: %v", u)
	}
	// A tab that stops saying it's in view (closed without a word) stops
	// counting after a minute and a half.
	ada.do("POST", "/api/presence", api.Presence{Tab: "tab-2", Visible: true}, nil)
	clk.add(2 * time.Minute)
	mention("Stale")
	if got := ps.take(p); len(got) != 1 {
		t.Errorf("%d pushes past a stale tab", len(got))
	}

	// A test, even over a tab in view.
	var test api.PushTest
	if code, _ := ada.do("POST", "/api/push/test", nil, &test); code != 200 || test.Sent != 1 {
		t.Errorf("test: %d %+v", code, test)
	}
	// It leaves the icon as it is.
	if got := ps.take(p); len(got) != 1 || !got[0].n.Always || got[0].n.Unread != nil {
		t.Errorf("test push: %+v", got)
	}

	// A browser the push service says is gone is forgotten.
	ada.do("POST", "/api/push/subscriptions", ps.registration("/push/gone"), nil)
	mention("To both")
	ps.take(p)
	subs, _ := p.st.PushSubscriptions(context.Background(), p.userID("ada"))
	if len(subs) != 1 || !strings.HasSuffix(subs[0].Endpoint, "/push/ada") {
		t.Errorf("subscriptions after a 410: %+v", subs)
	}

	// Turned off: nothing more, and nothing to test.
	if code, _ := ada.do("DELETE", "/api/push/subscriptions", api.PushRegistration{Endpoint: reg.Endpoint}, nil); code != 204 {
		t.Fatalf("unsubscribe: %d", code)
	}
	mention("After")
	if got := ps.take(p); len(got) != 0 {
		t.Errorf("pushed after unsubscribing: %+v", got)
	}
	if code, prob := ada.do("POST", "/api/push/test", nil, nil); code != 409 || prob.Code != "no_subscriptions" {
		t.Errorf("test without subscriptions: %d %v", code, prob)
	}
}
