package webui

import (
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func TestPageNonce(t *testing.T) {
	index := []byte(`<head><!--app-head--></head>`)
	seen := map[string]bool{}
	for range 2 {
		w := httptest.NewRecorder()
		page(w, httptest.NewRequest("GET", "/t/abc", nil), index)
		m := regexp.MustCompile(`content="([^"]+)"`).FindStringSubmatch(w.Body.String())
		if m == nil {
			t.Fatalf("no nonce in %q", w.Body.String())
		}
		if !strings.Contains(w.Header().Get("Content-Security-Policy"), "'nonce-"+m[1]+"'") {
			t.Errorf("CSP %q lacks the page's nonce %s", w.Header().Get("Content-Security-Policy"), m[1])
		}
		if seen[m[1]] {
			t.Error("the same nonce twice")
		}
		seen[m[1]] = true
	}
	if strings.Contains(CSP(""), "nonce") {
		t.Error("an empty nonce is in the policy")
	}
}
