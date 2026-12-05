package server

import (
	"context"
	"strings"
	"testing"
	"time"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter-web/internal/auth"
)

func TestAdmin(t *testing.T) {
	p, _, clk, people := syncPod(t)
	ada, bob, carol := people["ada"], people["bob"], people["carol"]
	p.s.limits = newLimiter() // one address plays everyone here
	adaID, bobID, carolID := p.userID("ada"), p.userID("bob"), p.userID("carol")
	yes, no := true, false

	for _, path := range []string{"/api/admin/stats", "/api/admin/users", "/api/admin/invites", "/api/admin/certs",
		"/api/admin/feeds", "/api/admin/domains", "/api/admin/hook"} {
		code, prob := bob.do("GET", path, nil, nil)
		expect(t, "bob at "+path, code, prob, 403, "not_admin")
		code, prob = p.browser().do("GET", path, nil, nil)
		expect(t, "nobody at "+path, code, prob, 401, "signed_out")
	}

	// People.
	var users []api.AdminUser
	code, prob := ada.do("GET", "/api/admin/users", nil, &users)
	expect(t, "users", code, prob, 200, "")
	if len(users) != 3 || users[1].Nick != "bob" || users[1].InvitedBy != "ada" || users[1].IsAdmin || users[1].SeenAt == 0 ||
		users[1].Feed.URL != "http://pod.test/~bob/twtxt.txt" || !users[0].IsAdmin || users[0].InviteQuota != -1 {
		t.Fatalf("users = %+v", users)
	}

	var u api.AdminUser
	code, prob = ada.do("PATCH", "/api/admin/users/"+itoa(bobID), api.AdminUserChange{Admin: &yes}, &u)
	expect(t, "promote", code, prob, 200, "")
	if !u.IsAdmin || u.InviteQuota != -1 || !bob.session().User.IsAdmin {
		t.Fatalf("promoted bob = %+v", u)
	}
	three, minus := 3, -1
	code, prob = ada.do("PATCH", "/api/admin/users/"+itoa(carolID), api.AdminUserChange{InviteQuota: &three}, &u)
	expect(t, "quota", code, prob, 200, "")
	if u.InviteQuota != 3 || u.IsAdmin {
		t.Fatalf("carol with invites = %+v", u)
	}
	code, prob = ada.do("PATCH", "/api/admin/users/"+itoa(carolID), api.AdminUserChange{InviteQuota: &minus}, nil)
	expect(t, "negative quota", code, prob, 422, "invalid")
	if prob.Fields["inviteQuota"] == "" {
		t.Errorf("quota fields = %v", prob.Fields)
	}
	code, prob = ada.do("PATCH", "/api/admin/users/"+itoa(adaID), api.AdminUserChange{Admin: &no}, nil)
	expect(t, "demote yourself", code, prob, 409, "yourself")
	code, prob = ada.do("PATCH", "/api/admin/users/"+itoa(adaID), api.AdminUserChange{Disabled: &yes}, nil)
	expect(t, "disable yourself", code, prob, 409, "yourself")
	code, prob = ada.do("PATCH", "/api/admin/users/999", api.AdminUserChange{Disabled: &yes}, nil)
	expect(t, "nobody", code, prob, 404, "not_found")

	// Disabled: signed out, and no signing in, until enabled again.
	u = api.AdminUser{} // decoding leaves omitted fields as they were
	code, prob = ada.do("PATCH", "/api/admin/users/"+itoa(carolID), api.AdminUserChange{Disabled: &yes}, &u)
	expect(t, "disable", code, prob, 200, "")
	if !u.Disabled || u.SeenAt != 0 {
		t.Fatalf("disabled carol = %+v", u)
	}
	code, prob = carol.do("GET", "/api/timeline", nil, nil)
	expect(t, "disabled carol reads", code, prob, 401, "signed_out")
	code, prob = carol.do("POST", "/api/login", api.LoginRequest{Nick: "carol", Password: "carols password"}, nil)
	expect(t, "disabled carol signs in", code, prob, 401, "bad_credentials")
	code, prob = ada.do("POST", "/api/admin/users/"+itoa(carolID)+"/reset", nil, nil)
	expect(t, "reset link for a disabled account", code, prob, 409, "disabled")
	code, prob = ada.do("PATCH", "/api/admin/users/"+itoa(carolID), api.AdminUserChange{Disabled: &no}, nil)
	expect(t, "enable", code, prob, 200, "")
	code, prob = carol.do("POST", "/api/login", api.LoginRequest{Nick: "carol", Password: "carols password"}, nil)
	expect(t, "enabled carol signs in", code, prob, 200, "")

	// A reset link: whose it is, a new password, everyone signed out.
	var link api.ResetLink
	code, prob = ada.do("POST", "/api/admin/users/"+itoa(bobID)+"/reset", nil, &link)
	expect(t, "reset link", code, prob, 201, "")
	token, ok := strings.CutPrefix(link.URL, "http://pod.test/reset#token=")
	if !ok || time.UnixMilli(link.ExpiresAt).Sub(clk.now()) != 24*time.Hour {
		t.Fatalf("reset link = %+v", link)
	}
	anon := p.browser()
	var info api.ResetInfo
	code, prob = anon.do("POST", "/api/reset/check", api.ResetRequest{Token: token}, &info)
	expect(t, "reset check", code, prob, 200, "")
	if info.Nick != "bob" {
		t.Errorf("reset for %q", info.Nick)
	}
	code, prob = anon.do("POST", "/api/reset/check", api.ResetRequest{Token: "nope"}, nil)
	expect(t, "wrong reset token", code, prob, 404, "reset_invalid")
	code, prob = anon.do("POST", "/api/reset", api.ResetRequest{Token: token, Password: "short"}, nil)
	expect(t, "short new password", code, prob, 422, "invalid")
	var s api.Session
	code, prob = anon.do("POST", "/api/reset", api.ResetRequest{Token: token, Password: "bobs new password"}, &s)
	expect(t, "reset", code, prob, 200, "")
	if s.User == nil || s.User.Nick != "bob" {
		t.Fatalf("reset session = %+v", s.User)
	}
	code, prob = bob.do("GET", "/api/timeline", nil, nil)
	expect(t, "bob elsewhere after the reset", code, prob, 401, "signed_out")
	code, prob = anon.do("POST", "/api/reset", api.ResetRequest{Token: token, Password: "bobs third password"}, nil)
	expect(t, "reset twice", code, prob, 404, "reset_invalid")
	code, prob = bob.do("POST", "/api/login", api.LoginRequest{Nick: "bob", Password: "bobs new password"}, nil)
	expect(t, "bob signs in anew", code, prob, 200, "")
	// A newer link replaces the older; one past its day works no more.
	var first, second api.ResetLink
	ada.do("POST", "/api/admin/users/"+itoa(bobID)+"/reset", nil, &first)
	ada.do("POST", "/api/admin/users/"+itoa(bobID)+"/reset", nil, &second)
	code, prob = anon.do("POST", "/api/reset/check", api.ResetRequest{Token: strings.TrimPrefix(first.URL, "http://pod.test/reset#token=")}, nil)
	expect(t, "replaced link", code, prob, 404, "reset_invalid")
	if err := p.st.CreateReset(context.Background(), bobID, auth.HashToken("old"), adaID, time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	code, prob = anon.do("POST", "/api/reset/check", api.ResetRequest{Token: "old"}, nil)
	expect(t, "expired link", code, prob, 404, "reset_invalid")

	// Invites: anyone's, withdrawn by an admin and given back.
	var inv api.Invite
	code, prob = carol.do("POST", "/api/me/invites", nil, &inv)
	expect(t, "carol invites", code, prob, 201, "")
	var invs []api.Invite
	code, prob = ada.do("GET", "/api/admin/invites", nil, &invs)
	expect(t, "invites", code, prob, 200, "")
	if len(invs) != 3 || invs[0].By != "carol" || invs[0].Status != "open" || invs[0].URL != "" || invs[1].UsedBy == "" {
		t.Fatalf("invites = %+v", invs)
	}
	code, prob = ada.do("DELETE", "/api/admin/invites/"+itoa(invs[0].ID), nil, nil)
	expect(t, "withdraw", code, prob, 204, "")
	code, prob = ada.do("DELETE", "/api/admin/invites/"+itoa(invs[0].ID), nil, nil)
	expect(t, "withdraw again", code, prob, 404, "not_found")
	var mine api.Invites
	carol.do("GET", "/api/me/invites", nil, &mine)
	if mine.Left != 3 || mine.Items[0].Status != "revoked" {
		t.Errorf("carol's invites after = %+v", mine)
	}

	// Domains: verified by an admin without DNS, and removed.
	var d api.Domain
	code, prob = carol.do("POST", "/api/me/domains", api.DomainRequest{Host: "carol.example"}, &d)
	expect(t, "add a domain", code, prob, 201, "")
	var ds []api.AdminDomain
	ada.do("GET", "/api/admin/domains", nil, &ds)
	if len(ds) != 1 || ds[0].Owner != "carol" || ds[0].VerifiedAt != 0 {
		t.Fatalf("domains = %+v", ds)
	}
	var ad api.AdminDomain
	code, prob = ada.do("POST", "/api/admin/domains/carol.example/verify", nil, &ad)
	expect(t, "verify", code, prob, 200, "")
	if ad.VerifiedAt == 0 || ad.FeedURL != "http://carol.example/twtxt.txt" {
		t.Errorf("verified = %+v", ad)
	}
	if code := p.ask("carol.example"); code != 200 {
		t.Errorf("ask after verifying = %d", code)
	}
	code, prob = ada.do("DELETE", "/api/admin/domains/carol.example", nil, nil)
	expect(t, "remove a domain", code, prob, 204, "")
	if code := p.ask("carol.example"); code == 200 {
		t.Errorf("ask after removing = %d", code)
	}
	code, prob = ada.do("DELETE", "/api/admin/domains/carol.example", nil, nil)
	expect(t, "remove it again", code, prob, 404, "not_found")

	// Numbers, and the lists with nothing in them.
	var st api.AdminStats
	code, prob = ada.do("GET", "/api/admin/stats", nil, &st)
	expect(t, "stats", code, prob, 200, "")
	if st.People != 3 || st.Admins != 2 || st.Disabled != 0 || st.Version != "test" || st.DatabaseBytes == 0 || st.StartedAt == 0 || st.SyncMS != 300_000 {
		t.Errorf("stats = %+v", st)
	}
	var hook api.AdminHook
	ada.do("GET", "/api/admin/hook", nil, &hook)
	if hook.Command != "" || hook.Runs == nil || len(hook.Runs) != 0 {
		t.Errorf("hook = %+v", hook)
	}
	for _, path := range []string{"/api/admin/certs", "/api/admin/feeds"} {
		var raw []any
		code, prob = ada.do("GET", path, nil, &raw)
		expect(t, path, code, prob, 200, "")
		if raw == nil || len(raw) != 0 {
			t.Errorf("%s = %v", path, raw)
		}
	}
	var c api.Counts
	ada.do("GET", "/api/counts", nil, &c)
	if c.Admin != 0 {
		t.Errorf("counts = %+v", c)
	}
}
