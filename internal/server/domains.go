package server

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"git.mills.io/fastidious/twtxter/twtxt"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter-web/internal/pod"
	"git.mills.io/fastidious/twtxter-web/internal/store"
)

// Custom domains: a person points a domain at the pod and proves it's
// theirs with a DNS TXT record; the domain then serves their feed (only
// their feed, its archives and avatar), and the feed lists the address as
// another "# url". Caddy asks /_caddy/ask before getting a certificate.
//
// Pod domains are an admin's, for everyone here: each serves the feed of
// whoever uses it at /~nick/twtxt.txt, as the pod's own address does.
//
// Any of a person's addresses can be their feed's main address: the one
// the pod knows it by, and its identity, while it has no twts.

func (s *Server) domains(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/me/domains", s.authed(s.listDomains))
	mux.HandleFunc("POST /api/me/domains", s.authed(s.addDomain))
	mux.HandleFunc("POST /api/me/domains/{host}/verify", s.authed(s.limited(s.verifyDomain)))
	mux.HandleFunc("POST /api/me/domains/{host}/use", s.authed(s.useDomain))
	mux.HandleFunc("DELETE /api/me/domains/{host}", s.authed(s.deleteDomain))
	mux.HandleFunc("POST /api/me/domains/{host}/main", s.authed(s.makeMain))
	mux.HandleFunc("DELETE /api/me/domains/{host}/main", s.authed(s.unmakeMain))
	mux.HandleFunc("GET /_caddy/ask", s.caddyAsk)
}

// recordPrefix names the TXT record that proves a domain.
const recordPrefix = "_twtxter."

var (
	hostLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	feedPath  = regexp.MustCompile(`^(/[A-Za-z0-9._~-]+)*/[A-Za-z0-9_~-][A-Za-z0-9._~-]*\.txt$`)
)

// normHost is a domain as the pod keeps it: lower case, no port, no
// trailing dot; ok is false for anything that isn't a DNS name.
func normHost(h string) (string, bool) {
	h = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(h)), ".")
	if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	}
	if h == "" || len(h) > 253 || net.ParseIP(h) != nil {
		return "", false
	}
	labels := strings.Split(h, ".")
	if len(labels) < 2 {
		return "", false
	}
	for _, l := range labels {
		if !hostLabel.MatchString(l) {
			return "", false
		}
	}
	return h, true
}

// podHost is the host of the pod's own address.
func (s *Server) podHost() string { h, _ := normHost(s.cfg.Public.Host); return h }

func (s *Server) domainURL(d store.Domain) string {
	return s.cfg.Public.Scheme + "://" + d.Host + d.FeedPath
}

// podDomainURL is where a person's feed answers on a pod domain.
func (s *Server) podDomainURL(host, nick string) string {
	return s.cfg.Public.Scheme + "://" + host + "/~" + nick + "/twtxt.txt"
}

// mainState is what decides an address's part in a person's feed: the
// address the pod knows the feed by, the identity its twts are hashed
// with, whether it has any twts yet, and its address on the pod.
type mainState struct {
	url, hashURL, podURL, nick string
	empty                      bool
}

func (s *Server) mainState(ctx context.Context, userID int64) (mainState, error) {
	u, err := s.st.UserByID(ctx, userID)
	if err != nil {
		return mainState{}, err
	}
	f, err := s.st.LocalFeed(ctx, userID)
	if err != nil {
		return mainState{}, err
	}
	has, err := s.st.HasTwts(ctx, f.ID)
	return mainState{url: f.URL, hashURL: f.HashURL, podURL: s.feedURL(u.Nick), nick: u.Nick, empty: !has}, err
}

// mainFlags says whether an address the feed answers at is its main one,
// and whether that can change now: freely until there are twts, then only
// to the identity they're hashed with.
func mainFlags(out *api.Domain, m mainState) {
	out.Main = twtxt.SameFeedURL(m.url, out.FeedURL)
	to := out.FeedURL
	if out.Main {
		to = m.podURL
	}
	out.Switchable = m.empty || twtxt.SameFeedURL(m.hashURL, to)
}

func (s *Server) domainOut(d store.Domain, m mainState) api.Domain {
	out := api.Domain{Host: d.Host, FeedURL: s.domainURL(d), RecordName: recordPrefix + d.Host,
		RecordValue: "twtxter-verify=" + d.Token, VerifiedAt: d.VerifiedAt}
	if d.VerifiedAt != 0 {
		mainFlags(&out, m)
	}
	return out
}

func (s *Server) podDomainOut(host string, inUse bool, m mainState) api.Domain {
	out := api.Domain{Host: host, FeedURL: s.podDomainURL(host, m.nick), Pod: true, InUse: inUse}
	if inUse {
		mainFlags(&out, m)
	}
	return out
}

func (s *Server) listDomains(w http.ResponseWriter, r *http.Request) {
	s.writeDomains(w, r, viewer(r).ID)
}

// writeDomains answers a person's domains, then the pod's.
func (s *Server) writeDomains(w http.ResponseWriter, r *http.Request, userID int64) {
	ctx := r.Context()
	ds, err := s.st.Domains(ctx, userID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	pds, err := s.st.PodDomains(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	using, err := s.st.PodDomainsOf(ctx, userID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	m, err := s.mainState(ctx, userID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := []api.Domain{}
	for _, d := range ds {
		out = append(out, s.domainOut(d, m))
	}
	for _, d := range pds {
		out = append(out, s.podDomainOut(d.Host, slices.Contains(using, d.Host), m))
	}
	s.json(w, http.StatusOK, map[string][]api.Domain{"items": out})
}

func (s *Server) addDomain(w http.ResponseWriter, r *http.Request) {
	var req api.DomainRequest
	if !s.decode(w, r, &req) {
		return
	}
	host, ok := normHost(req.Host)
	if !ok {
		s.problemFields(w, http.StatusUnprocessableEntity, "bad_host", "That isn't a domain name", "", map[string]string{"host": "Enter a domain such as feed.example.com."})
		return
	}
	if host == s.podHost() {
		s.problemFields(w, http.StatusUnprocessableEntity, "bad_host", "That's the pod's own domain", "", map[string]string{"host": "Enter a domain of your own."})
		return
	}
	p := strings.TrimSpace(req.Path)
	if p == "" {
		p = "/twtxt.txt"
	}
	if !feedPath.MatchString(p) || strings.Contains(p, "..") {
		s.problemFields(w, http.StatusUnprocessableEntity, "bad_path", "That isn't a feed path", "", map[string]string{"path": "A path such as /twtxt.txt, ending in .txt."})
		return
	}
	b := make([]byte, 15)
	_, _ = rand.Read(b)
	d := store.Domain{Host: host, UserID: viewer(r).ID, FeedPath: p, Token: strings.ToLower(base32.StdEncoding.EncodeToString(b)), CreatedAt: s.now().UnixMilli()}
	if err := s.st.AddDomain(r.Context(), d); errors.Is(err, store.ErrDomainTaken) {
		hint := "Someone here already added it."
		if _, err := s.st.PodDomainByHost(r.Context(), host); err == nil {
			hint = "It's one of the pod's domains: use it from the list instead."
		}
		s.problemFields(w, http.StatusConflict, "domain_taken", "That domain is already on this pod", "", map[string]string{"host": hint})
		return
	} else if err != nil {
		s.fail(w, r, err)
		return
	}
	s.json(w, http.StatusCreated, s.domainOut(d, mainState{}))
}

func (s *Server) ownDomain(w http.ResponseWriter, r *http.Request) (store.Domain, bool) {
	host, _ := normHost(r.PathValue("host"))
	d, err := s.st.DomainByHost(r.Context(), host)
	if errors.Is(err, store.ErrNotFound) || (err == nil && d.UserID != viewer(r).ID) {
		s.problem(w, http.StatusNotFound, "not_found", "No such domain", "")
		return d, false
	}
	if err != nil {
		s.fail(w, r, err)
		return d, false
	}
	return d, true
}

// address is where the viewer's feed answers, or could, on a domain:
// their own, or one of the pod's.
type address struct {
	host   string
	url    string
	pod    bool
	active bool // verified, or in use
	own    store.Domain
}

// addressOf is the viewer's address on the domain the path names, or a
// 404.
func (s *Server) addressOf(w http.ResponseWriter, r *http.Request) (address, bool) {
	ctx := r.Context()
	u := viewer(r)
	host, _ := normHost(r.PathValue("host"))
	d, err := s.st.DomainByHost(ctx, host)
	switch {
	case err == nil && d.UserID == u.ID:
		return address{host: host, url: s.domainURL(d), active: d.VerifiedAt != 0, own: d}, true
	case err != nil && !errors.Is(err, store.ErrNotFound):
		s.fail(w, r, err)
		return address{}, false
	}
	switch _, err := s.st.PodDomainByHost(ctx, host); {
	case err == nil:
		uses, err := s.st.UsesPodDomain(ctx, host, u.ID)
		if err != nil {
			s.fail(w, r, err)
			return address{}, false
		}
		return address{host: host, url: s.podDomainURL(host, u.Nick), pod: true, active: uses}, true
	case !errors.Is(err, store.ErrNotFound):
		s.fail(w, r, err)
		return address{}, false
	}
	s.problem(w, http.StatusNotFound, "not_found", "No such domain", "")
	return address{}, false
}

func (s *Server) verifyDomain(w http.ResponseWriter, r *http.Request) {
	d, ok := s.ownDomain(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	if d.VerifiedAt == 0 {
		want := "twtxter-verify=" + d.Token
		txts, err := s.lookupTXT(ctx, recordPrefix+d.Host)
		found := false
		for _, t := range txts {
			found = found || strings.TrimSpace(t) == want
		}
		if !found {
			out := s.domainOut(d, mainState{})
			out.Error = "No TXT record " + recordPrefix + d.Host + " with the value " + want + " yet. DNS changes can take a while to show."
			if err != nil {
				var dnsErr *net.DNSError
				if !errors.As(err, &dnsErr) || !dnsErr.IsNotFound {
					out.Error = "The DNS lookup failed: " + err.Error()
				}
			}
			s.json(w, http.StatusOK, out)
			return
		}
		if err := s.st.VerifyDomain(ctx, d.Host, s.now()); err != nil && !errors.Is(err, store.ErrNotFound) {
			s.fail(w, r, err)
			return
		}
		d.VerifiedAt = s.now().UnixMilli()
		// A feed that was there before has its readers: they're no news.
		if err := s.st.QuietFollowers(ctx, d.UserID, s.now().Add(store.FollowersQuiet)); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	if err := s.reconcileDomains(ctx, d.UserID); errors.Is(err, store.ErrAliasTaken) {
		s.problem(w, http.StatusConflict, "domain_taken", "Another feed here has that address", "")
		return
	} else if err != nil {
		s.fail(w, r, err)
		return
	}
	m, err := s.mainState(ctx, d.UserID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.json(w, http.StatusOK, s.domainOut(d, m))
}

// useDomain starts using a pod domain: the feed answers there and lists
// the address. It answers the domains, as listDomains.
func (s *Server) useDomain(w http.ResponseWriter, r *http.Request) {
	a, ok := s.addressOf(w, r)
	if !ok {
		return
	}
	if !a.pod {
		s.problem(w, http.StatusNotFound, "not_found", "No such pod domain", "")
		return
	}
	ctx := r.Context()
	u := viewer(r)
	if !a.active {
		if err := s.st.UsePodDomain(ctx, a.host, u.ID, s.now()); err != nil {
			s.fail(w, r, err)
			return
		}
		if err := s.reconcileDomains(ctx, u.ID); err != nil {
			_ = s.st.StopPodDomain(ctx, a.host, u.ID)
			if errors.Is(err, store.ErrAliasTaken) {
				s.problem(w, http.StatusConflict, "domain_taken", "Another feed here has that address", "")
				return
			}
			s.fail(w, r, err)
			return
		}
	}
	s.writeDomains(w, r, u.ID)
}

// makeMain makes an address the feed's main one: its identity, and how
// people see it, on the pod and off. The pod's address stays one of its
// addresses. It answers the domains, as listDomains.
func (s *Server) makeMain(w http.ResponseWriter, r *http.Request) {
	a, ok := s.addressOf(w, r)
	if !ok {
		return
	}
	if !a.active {
		if a.pod {
			s.problem(w, http.StatusConflict, "not_in_use", "Use the domain first", "")
		} else {
			s.problem(w, http.StatusConflict, "not_verified", "Verify the domain first", "")
		}
		return
	}
	s.switchMain(w, r, viewer(r).ID, a.url)
}

// unmakeMain makes the pod's address the main one again.
func (s *Server) unmakeMain(w http.ResponseWriter, r *http.Request) {
	a, ok := s.addressOf(w, r)
	if !ok {
		return
	}
	u := viewer(r)
	f, err := s.st.LocalFeed(r.Context(), u.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !twtxt.SameFeedURL(f.URL, a.url) {
		s.writeDomains(w, r, u.ID)
		return
	}
	s.switchMain(w, r, u.ID, s.feedURL(u.Nick))
}

func (s *Server) switchMain(w http.ResponseWriter, r *http.Request, userID int64, url string) {
	ctx := r.Context()
	extra, err := s.feedAddresses(ctx, userID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	switch err := s.sync.SetMain(ctx, userID, url, extra); {
	case errors.Is(err, pod.ErrNotEmpty):
		s.problem(w, http.StatusConflict, "feed_not_empty", "Your feed already has twts",
			"Twts are hashed with the feed's main address, so it can't change once there are any.")
		return
	case errors.Is(err, store.ErrAliasTaken):
		s.problem(w, http.StatusConflict, "domain_taken", "Another feed here has that address", "")
		return
	case err != nil:
		s.fail(w, r, err)
		return
	}
	s.view.Invalidate()
	s.writeDomains(w, r, userID)
}

// deleteDomain removes one of the viewer's domains, or stops using one of
// the pod's.
func (s *Server) deleteDomain(w http.ResponseWriter, r *http.Request) {
	a, ok := s.addressOf(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	var err error
	switch {
	case !a.pod:
		err = s.dropDomain(ctx, a.own)
	case a.active:
		u := viewer(r)
		if err = s.st.StopPodDomain(ctx, a.host, u.ID); err == nil {
			err = s.dropAddress(ctx, u.ID, a.url)
		}
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// dropDomain removes someone's own domain.
func (s *Server) dropDomain(ctx context.Context, d store.Domain) error {
	if err := s.st.DeleteDomain(ctx, d.Host, d.UserID); err != nil {
		return err
	}
	return s.dropAddress(ctx, d.UserID, s.domainURL(d))
}

// dropPodDomain removes a pod domain from the pod, and from the feeds of
// everyone who used it.
func (s *Server) dropPodDomain(ctx context.Context, host string) error {
	users, err := s.st.PodDomainUsers(ctx, host)
	if err != nil {
		return err
	}
	if err := s.st.DeletePodDomain(ctx, host); err != nil {
		return err
	}
	var first error
	for _, id := range users {
		u, err := s.st.UserByID(ctx, id)
		if err == nil {
			err = s.dropAddress(ctx, id, s.podDomainURL(host, u.Nick))
		}
		if err != nil {
			s.log.Warn("pod domain", "host", host, "user", id, "err", err)
			if first == nil {
				first = err
			}
		}
	}
	return first
}

// dropAddress forgets an address whose domain went: the feed stops
// listing it, and the pod's address is main again if it was. A feed whose
// twts are hashed with it keeps it as its identity, as an imported feed
// keeps its original address, and the pod still knows the feed by it.
func (s *Server) dropAddress(ctx context.Context, userID int64, url string) error {
	if err := s.reconcileDomains(ctx, userID); err != nil {
		return err
	}
	f, err := s.st.LocalFeed(ctx, userID)
	if err != nil {
		return err
	}
	if !twtxt.SameFeedURL(f.HashURL, url) {
		if err := s.st.RemoveAlias(ctx, f.ID, twtxt.NormalizeFeedURL(url)); err != nil {
			return err
		}
		s.view.Invalidate()
	}
	return nil
}

// feedAddresses are every address a person's feed answers at: the pod's,
// then their verified domains, then the pod domains they use.
func (s *Server) feedAddresses(ctx context.Context, userID int64) ([]string, error) {
	u, err := s.st.UserByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	ds, err := s.st.Domains(ctx, userID)
	if err != nil {
		return nil, err
	}
	using, err := s.st.PodDomainsOf(ctx, userID)
	if err != nil {
		return nil, err
	}
	urls := []string{s.feedURL(u.Nick)}
	for _, d := range ds {
		if d.VerifiedAt != 0 {
			urls = append(urls, s.domainURL(d))
		}
	}
	for _, h := range using {
		urls = append(urls, s.podDomainURL(h, u.Nick))
	}
	return urls, nil
}

// reconcileDomains makes a person's feed list their addresses, and the
// pod know the feed by them. A main address the feed no longer answers at
// gives way to the pod's.
func (s *Server) reconcileDomains(ctx context.Context, userID int64) error {
	f, err := s.st.LocalFeed(ctx, userID)
	if err != nil {
		return err
	}
	urls, err := s.feedAddresses(ctx, userID)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(urls, func(u string) bool { return twtxt.SameFeedURL(u, f.URL) }) {
		if err := s.sync.ResetMain(ctx, userID, urls[0], urls); err != nil {
			return err
		}
		if f, err = s.st.LocalFeed(ctx, userID); err != nil {
			return err
		}
	}
	for _, u := range urls {
		if err := s.st.AddAlias(ctx, f.ID, u, twtxt.NormalizeFeedURL(u)); err != nil {
			return err
		}
	}
	if err := s.sync.SetURLs(ctx, userID, urls); err != nil {
		return err
	}
	s.view.Invalidate()
	return nil
}

// caddyAsk tells Caddy which domains to get certificates for: the pod's
// own, its pod domains and verified custom domains. Only Caddy may ask:
// loopback or a trusted proxy, asking for itself. A request it relays
// carries forwarding headers, and comes from someone else.
func (s *Server) caddyAsk(w http.ResponseWriter, r *http.Request) {
	ap, err := netip.ParseAddrPort(r.RemoteAddr)
	relayed := r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("Forwarded") != ""
	if err != nil || relayed || !(ap.Addr().Unmap().IsLoopback() || s.trusted(ap.Addr().Unmap())) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	host, ok := normHost(r.URL.Query().Get("domain"))
	if ok && host == s.podHost() {
		w.WriteHeader(http.StatusOK)
		return
	}
	if d, err := s.st.DomainByHost(r.Context(), host); ok && err == nil && d.VerifiedAt != 0 {
		w.WriteHeader(http.StatusOK)
		return
	}
	if _, err := s.st.PodDomainByHost(r.Context(), host); ok && err == nil {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Error(w, "unknown domain", http.StatusNotFound)
}

// withDomains serves custom domains and pod domains: feeds, the files
// beside them and nothing else. The app is never served on them.
func (s *Server) withDomains(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, ok := normHost(r.Host)
		if !ok || host == s.podHost() {
			next.ServeHTTP(w, r)
			return
		}
		d, err := s.st.DomainByHost(r.Context(), host)
		if errors.Is(err, store.ErrNotFound) {
			switch _, err := s.st.PodDomainByHost(r.Context(), host); {
			case err == nil:
				s.servePodDomain(w, r, host)
			case errors.Is(err, store.ErrNotFound):
				next.ServeHTTP(w, r) // reached by address, or a name the admin set up
			default:
				s.fail(w, r, err)
			}
			return
		}
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if d.VerifiedAt == 0 {
			http.Error(w, "This domain isn't verified yet.", http.StatusMisdirectedRequest)
			return
		}
		u, err := s.st.UserByID(r.Context(), d.UserID)
		if err != nil || u.Disabled {
			http.NotFound(w, r)
			return
		}
		if !getOrHead(w, r) {
			return
		}
		p := r.URL.Path
		dir := s.sync.FeedDir(u.ID)
		switch {
		case p == d.FeedPath:
			s.sawReader(r, u.ID)
			s.serveFile(w, r, dir+"/twtxt.txt")
		case path.Dir(p) == path.Dir(d.FeedPath) && siblingFile.MatchString(path.Base(p)):
			s.serveFile(w, r, dir+"/"+path.Base(p))
		default:
			http.Redirect(w, r, s.cfg.PublicURL+"/~"+u.Nick, http.StatusMovedPermanently)
		}
	})
}

// servePodDomain serves a pod domain: at /~nick/, the feed of each person
// who uses it and the files beside it. Anything else is on the pod.
func (s *Server) servePodDomain(w http.ResponseWriter, r *http.Request, host string) {
	if !getOrHead(w, r) {
		return
	}
	m := feedFile.FindStringSubmatch(r.URL.Path)
	if m == nil {
		http.Redirect(w, r, s.cfg.PublicURL+r.URL.EscapedPath(), http.StatusMovedPermanently)
		return
	}
	ctx := r.Context()
	u, err := s.st.UserByNick(ctx, m[1])
	if errors.Is(err, store.ErrNotFound) || (err == nil && u.Disabled) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	switch uses, err := s.st.UsesPodDomain(ctx, host, u.ID); {
	case err != nil:
		s.fail(w, r, err)
	case !uses:
		http.NotFound(w, r)
	default:
		if m[2] == "twtxt.txt" {
			s.sawReader(r, u.ID)
		}
		s.serveFile(w, r, filepath.Join(s.sync.FeedDir(u.ID), m[2]))
	}
}

// getOrHead answers 405 to anything but reading.
func getOrHead(w http.ResponseWriter, r *http.Request) bool {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return true
	}
	w.Header().Set("Allow", "GET, HEAD")
	http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	return false
}

// siblingFile is a file served beside a feed: an archive or the avatar.
var siblingFile = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]*\.(?:txt|png|jpg)$`)
