package server

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter-web/internal/auth"
	"git.mills.io/fastidious/twtxter-web/internal/store"
	"git.mills.io/fastidious/twtxter/fetch"
)

// The pod's admin pages: its people, invites, domains, certificates,
// publish hook and numbers. And the link an admin makes for someone who
// forgot their password.

func (s *Server) adminRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/admin/stats", s.admin(s.adminStats))
	mux.HandleFunc("GET /api/admin/users", s.admin(s.adminUsers))
	mux.HandleFunc("PATCH /api/admin/users/{id}", s.admin(s.changeUser))
	mux.HandleFunc("DELETE /api/admin/users/{id}", s.admin(s.deleteUser))
	mux.HandleFunc("POST /api/admin/users/{id}/reset", s.admin(s.resetLink))
	mux.HandleFunc("GET /api/admin/invites", s.admin(s.adminInvites))
	mux.HandleFunc("DELETE /api/admin/invites/{id}", s.admin(s.withdrawInvite))
	mux.HandleFunc("GET /api/admin/certs", s.admin(s.adminCerts))
	mux.HandleFunc("GET /api/admin/feeds", s.admin(s.failingFeeds))
	mux.HandleFunc("POST /api/admin/feeds/{id}/fetch", s.admin(s.fetchFeedNow))
	mux.HandleFunc("GET /api/admin/domains", s.admin(s.adminDomains))
	mux.HandleFunc("POST /api/admin/domains", s.admin(s.adminAddPodDomain))
	mux.HandleFunc("POST /api/admin/domains/{host}/verify", s.admin(s.adminVerifyDomain))
	mux.HandleFunc("DELETE /api/admin/domains/{host}", s.admin(s.adminRemoveDomain))
	mux.HandleFunc("GET /api/admin/hook", s.admin(s.adminHook))
	mux.HandleFunc("PUT /api/admin/reading", s.admin(s.setOpenReading))
	mux.HandleFunc("PUT /api/admin/description", s.admin(s.setPodDescription))
	mux.HandleFunc("PUT /api/admin/wordmark", s.admin(s.setWordmark))
	mux.HandleFunc("GET /api/admin/archives", s.admin(s.adminArchives))
	mux.HandleFunc("PUT /api/admin/archives", s.admin(s.setArchives))

	// Signed out: the reset link's page.
	mux.HandleFunc("POST /api/reset/check", s.limited(s.resetInfo))
	mux.HandleFunc("POST /api/reset", s.limited(s.reset))
}

// admin answers 403 unless an admin is signed in.
func (s *Server) admin(h http.HandlerFunc) http.HandlerFunc {
	return s.authed(func(w http.ResponseWriter, r *http.Request) {
		if !viewer(r).IsAdmin {
			s.problem(w, http.StatusForbidden, "not_admin", "Only an admin can do that", "")
			return
		}
		h(w, r)
	})
}

func unixMS(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

// People.

func (s *Server) adminUser(ctx context.Context, u store.User, st store.UserStats) (api.AdminUser, error) {
	own, err := s.ownFeed(ctx, u)
	if err != nil {
		return api.AdminUser{}, err
	}
	a := s.apiUser(u, own)
	return api.AdminUser{
		ID: u.ID, Nick: u.Nick, Feed: a.Feed, IsAdmin: u.IsAdmin, InviteQuota: a.InviteQuota, Disabled: u.Disabled,
		InvitedBy: st.InvitedBy, CreatedAt: u.CreatedAt.UnixMilli(), SeenAt: unixMS(st.SeenAt),
		Twts: st.Twts, Following: st.Following, Passkeys: st.Passkeys,
	}, nil
}

func (s *Server) adminUsers(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	users, err := s.st.Users(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	stats, err := s.st.AllUserStats(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := make([]api.AdminUser, 0, len(users))
	for _, u := range users {
		a, err := s.adminUser(ctx, u, stats[u.ID])
		if err != nil {
			s.fail(w, r, err)
			return
		}
		out = append(out, a)
	}
	s.json(w, http.StatusOK, out)
}

// targetUser is the account the path names, or a 404.
func (s *Server) targetUser(w http.ResponseWriter, r *http.Request) (store.User, bool) {
	var u store.User
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		err = store.ErrNotFound
	} else {
		u, err = s.st.UserByID(r.Context(), id)
	}
	if errors.Is(err, store.ErrNotFound) {
		s.problem(w, http.StatusNotFound, "not_found", "No such account", "")
		return u, false
	}
	if err != nil {
		s.fail(w, r, err)
		return u, false
	}
	return u, true
}

// maxQuota bounds the invites an admin hands out at once.
const maxQuota = 1000

func (s *Server) changeUser(w http.ResponseWriter, r *http.Request) {
	u, ok := s.targetUser(w, r)
	if !ok {
		return
	}
	var req api.AdminUserChange
	if !s.decode(w, r, &req) {
		return
	}
	ctx, me := r.Context(), viewer(r)
	// An admin can't demote or disable themself, so the pod always keeps
	// one who can sign in.
	if u.ID == me.ID && (req.Admin != nil && !*req.Admin || req.Disabled != nil && *req.Disabled) {
		s.problem(w, http.StatusConflict, "yourself", "Not your own account", "Another admin can do that for you, so the pod always has one.")
		return
	}
	// A disabled account can't become an admin: enabling it comes first.
	if req.Admin != nil && *req.Admin && !u.IsAdmin && u.Disabled {
		s.problem(w, http.StatusConflict, "disabled", "The account is disabled", "Enable it first.")
		return
	}
	if q := req.InviteQuota; q != nil && (*q < 0 || *q > maxQuota) {
		s.problemFields(w, http.StatusUnprocessableEntity, "invalid", "Check the form", "",
			map[string]string{"inviteQuota": "From 0 to " + strconv.Itoa(maxQuota) + "."})
		return
	}
	var changes []any
	if req.Admin != nil && *req.Admin != u.IsAdmin {
		if err := s.st.SetAdmin(ctx, u.ID, *req.Admin); err != nil {
			s.fail(w, r, err)
			return
		}
		changes = append(changes, "admin", *req.Admin)
	}
	if req.InviteQuota != nil && *req.InviteQuota != u.InviteQuota {
		if err := s.st.SetInviteQuota(ctx, u.ID, *req.InviteQuota); err != nil {
			s.fail(w, r, err)
			return
		}
		changes = append(changes, "invites", *req.InviteQuota)
	}
	if req.Disabled != nil && *req.Disabled != u.Disabled {
		if err := s.st.SetDisabled(ctx, u.ID, *req.Disabled); err != nil {
			s.fail(w, r, err)
			return
		}
		if *req.Disabled {
			s.hub.Close(u.ID) // their open tabs too
		}
		changes = append(changes, "disabled", *req.Disabled)
	}
	if len(changes) > 0 {
		s.log.Info("account changed", append([]any{"user", u.Nick, "by", me.Nick}, changes...)...)
	}
	s.answerUser(w, r, u.ID)
}

// deleteUser deletes an account for good, with its feed, twts, uploads
// and domains. Only a disabled one, so it takes two steps, and never the
// admin's own. Its nick is free again: whoever takes it starts an empty
// feed at the same address, which followers elsewhere keep fetching until
// they unfollow. The people here who followed it no longer do.
func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request) {
	u, ok := s.targetUser(w, r)
	if !ok {
		return
	}
	// The admin's own account is never disabled while they're signed in.
	if !u.Disabled {
		s.problem(w, http.StatusConflict, "not_disabled", "Disable the account first", "Only a disabled account can be deleted.")
		return
	}
	if _, busy := s.importing.Load(u.ID); busy {
		s.problem(w, http.StatusConflict, "importing", "An import into this feed is running", "Try again once it's done.")
		return
	}
	ctx, me := r.Context(), viewer(r)
	d, err := s.sync.Remove(ctx, u)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.hub.Close(u.ID)
	for _, up := range d.Uploads {
		if err := os.Remove(filepath.Join(s.mediaDir(), up.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
			s.log.Warn("deleting a deleted account's upload", "user", u.Nick, "err", err)
		}
	}
	s.view.Invalidate()
	for _, id := range d.Followers {
		s.pushCounts(ctx, id)
	}
	s.log.Info("account deleted", "user", u.Nick, "by", me.Nick, "followers", len(d.Followers), "uploads", len(d.Uploads))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) answerUser(w http.ResponseWriter, r *http.Request, id int64) {
	ctx := r.Context()
	u, err := s.st.UserByID(ctx, id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	stats, err := s.st.AllUserStats(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	a, err := s.adminUser(ctx, u, stats[u.ID])
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.json(w, http.StatusOK, a)
}

// resetLink makes a link for someone to choose a new password: the pod
// has no email, so the admin sends it to them. It replaces any earlier
// link, and signs them out everywhere once used.
func (s *Server) resetLink(w http.ResponseWriter, r *http.Request) {
	u, ok := s.targetUser(w, r)
	if !ok {
		return
	}
	if u.Disabled {
		s.problem(w, http.StatusConflict, "disabled", "The account is disabled", "Enable it first.")
		return
	}
	code, hash := auth.NewInviteCode()
	expires := s.now().Add(api.ResetDays * 24 * time.Hour)
	if err := s.st.CreateReset(r.Context(), u.ID, hash, viewer(r).ID, expires); err != nil {
		s.fail(w, r, err)
		return
	}
	s.log.Info("password reset link", "user", u.Nick, "by", viewer(r).Nick)
	// In the fragment, so it reaches no server log.
	s.json(w, http.StatusCreated, api.ResetLink{URL: s.cfg.PublicURL + "/reset#token=" + code, ExpiresAt: expires.UnixMilli()})
}

func (s *Server) resetProblem(w http.ResponseWriter) {
	s.problem(w, http.StatusNotFound, "reset_invalid", "This link doesn't work",
		"It's been used, it's more than a day old, or a newer one replaced it. Ask an admin for another.")
}

func (s *Server) resetInfo(w http.ResponseWriter, r *http.Request) {
	var req api.ResetRequest
	if !s.decode(w, r, &req) {
		return
	}
	u, err := s.st.ResetUser(r.Context(), auth.HashToken(req.Token))
	if errors.Is(err, store.ErrNotFound) {
		s.resetProblem(w)
		return
	} else if err != nil {
		s.fail(w, r, err)
		return
	}
	s.json(w, http.StatusOK, api.ResetInfo{Nick: u.Nick})
}

func (s *Server) reset(w http.ResponseWriter, r *http.Request) {
	var req api.ResetRequest
	if !s.decode(w, r, &req) {
		return
	}
	if err := auth.CheckNewPassword(req.Password); err != nil {
		s.problemFields(w, http.StatusUnprocessableEntity, "invalid", "Check the form", "", map[string]string{"password": err.Error()})
		return
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	u, err := s.st.UseReset(r.Context(), auth.HashToken(req.Token), hash)
	if errors.Is(err, store.ErrNotFound) {
		s.resetProblem(w)
		return
	} else if err != nil {
		s.fail(w, r, err)
		return
	}
	s.log.Info("password reset", "user", u.Nick)
	s.signedIn(w, r, u)
}

// Invites.

func (s *Server) adminInvites(w http.ResponseWriter, r *http.Request) {
	invs, err := s.st.AllInvites(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := make([]api.Invite, 0, len(invs))
	for _, inv := range invs {
		a := s.apiInvite(inv)
		a.By = inv.Inviter
		out = append(out, a)
	}
	s.json(w, http.StatusOK, out)
}

func (s *Server) withdrawInvite(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err := s.st.WithdrawInvite(r.Context(), id); errors.Is(err, store.ErrNotFound) {
		s.problem(w, http.StatusNotFound, "not_found", "No such invite", "That invite is used, expired or already withdrawn.")
		return
	} else if err != nil {
		s.fail(w, r, err)
		return
	}
	s.log.Info("invite withdrawn", "invite", id, "by", viewer(r).Nick)
	w.WriteHeader(http.StatusNoContent)
}

// Feeds: certificates waiting for review, and feeds failing.

func (s *Server) adminCerts(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pins, err := s.st.PendingPins(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	feeds, err := s.st.FeedsWithCertChanged(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	on := map[string][]string{}
	for _, f := range feeds {
		on[fetch.PinKey(f.URL)] = append(on[fetch.PinKey(f.URL)], f.URL)
	}
	out := make([]api.CertReview, 0, len(pins))
	for _, p := range pins {
		out = append(out, api.CertReview{Server: p.Server, Name: fetch.ServerName(p.Server), Trusted: p.Trusted, TrustedAt: p.TrustedAt,
			TrustedUntil: p.TrustedUntil, Presented: p.Presented, PresentedUntil: p.PresentedUntil, Feeds: on[p.Server]})
	}
	s.json(w, http.StatusOK, out)
}

func (s *Server) failingFeeds(w http.ResponseWriter, r *http.Request) {
	fs, err := s.st.FailingFeeds(r.Context(), 100)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := make([]api.FailingFeed, 0, len(fs))
	for _, f := range fs {
		out = append(out, api.FailingFeed{ID: f.ID, URL: f.URL, Nick: f.Nick, Status: f.Status, Error: f.Error,
			Failures: f.Failures, LastFetch: f.LastFetch, Readers: f.Readers})
	}
	s.json(w, http.StatusOK, out)
}

// fetchFeedNow fetches a feed at once, for an admin who'd rather not wait
// out its backoff, and answers with the feed as the fetch left it.
func (s *Server) fetchFeedNow(w http.ResponseWriter, r *http.Request) {
	f, ok := s.feedOr404(w, r)
	if !ok {
		return
	}
	switch {
	case f.LocalUserID != 0:
		s.problem(w, http.StatusUnprocessableEntity, "local_feed", "That feed is on this pod", "The pod has its own feeds without fetching them.")
		return
	case f.Status == "cert_changed":
		s.problem(w, http.StatusConflict, "cert_changed", "Its certificate is waiting for review", "Trust it or keep the old one first.")
		return
	}
	// A check the admin walks away from still ends, and is recorded: the
	// fetcher's own timeout bounds it.
	ctx := context.WithoutCancel(r.Context())
	f, err := s.sync.FetchNow(ctx, f)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.log.Info("fetch now", "feed", f.URL, "status", f.Status, "by", viewer(r).Nick)
	s.view.Invalidate()
	v, err := s.who(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out, err := s.view.Feed(ctx, v, f)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out.Cert = s.certReview(ctx, f)
	s.json(w, http.StatusOK, out)
}

// Domains.

func (s *Server) adminDomain(d store.Domain, owner string) api.AdminDomain {
	return api.AdminDomain{Host: d.Host, Owner: owner, FeedURL: s.domainURL(d), VerifiedAt: d.VerifiedAt, CreatedAt: d.CreatedAt}
}

func adminPodDomain(d store.PodDomain) api.AdminDomain {
	return api.AdminDomain{Host: d.Host, Pod: true, Users: d.Users, CreatedAt: d.CreatedAt}
}

// adminDomains lists people's own domains and the pod's, by host.
func (s *Server) adminDomains(w http.ResponseWriter, r *http.Request) {
	ds, err := s.st.AllDomains(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	pds, err := s.st.PodDomains(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := make([]api.AdminDomain, 0, len(ds)+len(pds))
	for _, d := range ds {
		out = append(out, s.adminDomain(d.Domain, d.Owner))
	}
	for _, d := range pds {
		out = append(out, adminPodDomain(d))
	}
	slices.SortFunc(out, func(a, b api.AdminDomain) int { return strings.Compare(a.Host, b.Host) })
	s.json(w, http.StatusOK, out)
}

// adminAddPodDomain adds a pod domain. It needs no TXT record: the admin
// points it at the pod, and Caddy gets its certificate.
func (s *Server) adminAddPodDomain(w http.ResponseWriter, r *http.Request) {
	var req api.DomainRequest
	if !s.decode(w, r, &req) {
		return
	}
	host, ok := normHost(req.Host)
	if !ok {
		s.problemFields(w, http.StatusUnprocessableEntity, "bad_host", "That isn't a domain name", "", map[string]string{"host": "Enter a domain such as example.com."})
		return
	}
	if host == s.podHost() {
		s.problemFields(w, http.StatusUnprocessableEntity, "bad_host", "That's the pod's own domain", "", map[string]string{"host": "Enter another domain."})
		return
	}
	ctx := r.Context()
	if err := s.st.AddPodDomain(ctx, host, s.now()); errors.Is(err, store.ErrDomainTaken) {
		hint := "It's one of the pod's domains already."
		if d, err := s.st.DomainByHost(ctx, host); err == nil {
			if owner, err := s.st.UserByID(ctx, d.UserID); err == nil {
				hint = "It's " + owner.Nick + "'s own domain. Remove it first, here or in their settings."
			}
		}
		s.problemFields(w, http.StatusConflict, "domain_taken", "That domain is already on this pod", "", map[string]string{"host": hint})
		return
	} else if err != nil {
		s.fail(w, r, err)
		return
	}
	s.log.Info("pod domain added", "host", host, "by", viewer(r).Nick)
	d, err := s.st.PodDomainByHost(ctx, host)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.json(w, http.StatusCreated, adminPodDomain(d))
}

// domainOf is the domain the path names, or a 404.
func (s *Server) domainOf(w http.ResponseWriter, r *http.Request) (store.Domain, bool) {
	host := strings.ToLower(r.PathValue("host"))
	d, err := s.st.DomainByHost(r.Context(), host)
	if errors.Is(err, store.ErrNotFound) {
		s.problem(w, http.StatusNotFound, "not_found", "No such domain", "")
		return d, false
	} else if err != nil {
		s.fail(w, r, err)
		return d, false
	}
	return d, true
}

// adminVerifyDomain verifies a domain without its TXT record: for an admin
// who knows it's theirs.
func (s *Server) adminVerifyDomain(w http.ResponseWriter, r *http.Request) {
	d, ok := s.domainOf(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	if d.VerifiedAt == 0 {
		if err := s.st.VerifyDomain(ctx, d.Host, s.now()); err != nil && !errors.Is(err, store.ErrNotFound) {
			s.fail(w, r, err)
			return
		}
		d.VerifiedAt = s.now().UnixMilli()
		s.log.Info("domain verified", "host", d.Host, "by", viewer(r).Nick)
	}
	if err := s.reconcileDomains(ctx, d.UserID); err != nil {
		s.fail(w, r, err)
		return
	}
	owner, err := s.st.UserByID(ctx, d.UserID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.json(w, http.StatusOK, s.adminDomain(d, owner.Nick))
}

// adminRemoveDomain removes someone's own domain or one of the pod's.
func (s *Server) adminRemoveDomain(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	host, _ := normHost(r.PathValue("host"))
	if _, err := s.st.PodDomainByHost(ctx, host); err == nil {
		if err := s.dropPodDomain(ctx, host); err != nil {
			s.fail(w, r, err)
			return
		}
		s.log.Info("pod domain removed", "host", host, "by", viewer(r).Nick)
		w.WriteHeader(http.StatusNoContent)
		return
	} else if !errors.Is(err, store.ErrNotFound) {
		s.fail(w, r, err)
		return
	}
	d, ok := s.domainOf(w, r)
	if !ok {
		return
	}
	if err := s.dropDomain(ctx, d); err != nil {
		s.fail(w, r, err)
		return
	}
	s.log.Info("domain removed", "host", d.Host, "by", viewer(r).Nick)
	w.WriteHeader(http.StatusNoContent)
}

// The publish hook.

func (s *Server) adminHook(w http.ResponseWriter, r *http.Request) {
	runs, err := s.st.AllHookRuns(r.Context(), 100)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := api.AdminHook{Command: s.cfg.Publish.Hook, TimeoutMS: s.cfg.Publish.Timeout.Duration.Milliseconds(), Runs: make([]api.HookRun, 0, len(runs))}
	for _, h := range runs {
		out.Runs = append(out.Runs, api.HookRun{ID: h.ID, Nick: h.Nick, Action: h.Action, StartedAt: h.Started.UnixMilli(),
			DurationMS: h.Duration.Milliseconds(), OK: h.OK, Output: h.Output})
	}
	s.json(w, http.StatusOK, out)
}

// Numbers.

func (s *Server) adminStats(w http.ResponseWriter, r *http.Request) {
	st, err := s.st.Stats(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	db := filepath.Join(s.cfg.DataDir, store.File)
	s.json(w, http.StatusOK, api.AdminStats{
		Version: s.version, StartedAt: s.started.UnixMilli(),
		People: st.People, Admins: st.Admins, Disabled: st.Disabled, OpenInvites: st.OpenInvites,
		Feeds: st.Feeds, Failing: st.Failing, Twts: st.Twts, LocalTwts: st.LocalTwts, PendingCerts: st.PendingCerts,
		DatabaseBytes: diskBytes(db, db+"-wal"),
		MediaBytes:    diskBytes(s.mediaDir(), filepath.Join(s.cfg.DataDir, "feeds")),
		CacheBytes:    diskBytes(filepath.Join(s.cfg.DataDir, "cache")),
		SyncMS:        s.cfg.Sync.Interval.Duration.Milliseconds(),
	})
}

// diskBytes adds up the sizes of the files at or under each path.
func diskBytes(paths ...string) int64 {
	var n int64
	for _, p := range paths {
		_ = filepath.WalkDir(p, func(_ string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil // missing, or unreadable: nothing to add
			}
			if fi, err := d.Info(); err == nil {
				n += fi.Size()
			}
			return nil
		})
	}
	return n
}
