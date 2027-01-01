package server

import (
	"context"
	"strings"
	"testing"

	"git.mills.io/fastidious/twtxter-web/internal/api"
)

// The pod's wordmark: an admin writes it, everyone's session carries it,
// signed out too, and the pod's name stays as configured.
func TestWordmark(t *testing.T) {
	p, _, _, people := syncPod(t)
	ada, bob := people["ada"], people["bob"]
	anon := p.browser()
	name := anon.session().Pod.Name

	code, prob := bob.do("PUT", "/api/admin/wordmark", api.WordmarkRequest{Wordmark: "mine"}, nil)
	expect(t, "bob setting it", code, prob, 403, "not_admin")
	code, prob = ada.do("PUT", "/api/admin/wordmark", api.WordmarkRequest{Wordmark: strings.Repeat("é", 17)}, nil)
	expect(t, "too long", code, prob, 422, "too_long")
	if w := anon.session().Pod.Wordmark; w != "" {
		t.Errorf("before it's set: %q", w)
	}

	var pod api.Pod
	code, prob = ada.do("PUT", "/api/admin/wordmark", api.WordmarkRequest{Wordmark: "  the \n café "}, &pod)
	expect(t, "ada setting it", code, prob, 200, "")
	if got := anon.session().Pod; pod.Wordmark != "the café" || got.Wordmark != pod.Wordmark || got.Name != name {
		t.Errorf("wordmark: %q, signed out %q, pod %q", pod.Wordmark, got.Wordmark, got.Name)
	}
	// It's kept: a restarted pod loads it.
	p.s.wordmark.Store(nil)
	if err := p.s.loadWordmark(context.Background()); err != nil || p.s.podWordmark() != "the café" {
		t.Errorf("reloaded: %q %v", p.s.podWordmark(), err)
	}
	// Empty brings the client's own back.
	ada.do("PUT", "/api/admin/wordmark", api.WordmarkRequest{Wordmark: " "}, &pod)
	if pod.Wordmark != "" {
		t.Errorf("removed: %q", pod.Wordmark)
	}
}
