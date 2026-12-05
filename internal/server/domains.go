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
	"regexp"
	"strings"

	"git.mills.io/fastidious/twtxter/twtxt"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter-web/internal/store"
)

// Custom domains: a person points a domain at the pod and proves it's
// theirs with a DNS TXT record; the domain then serves their feed (only
// their feed, its archives and avatar), and the feed lists the address as
// another "# url". Caddy asks /_caddy/ask before getting a certificate.

func (s *Server) domains(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/me/domains", s.authed(s.listDomains))
	mux.HandleFunc("POST /api/me/domains", s.authed(s.addDomain))
	mux.HandleFunc("POST /api/me/domains/{host}/verify", s.authed(s.limited(s.verifyDomain)))
	mux.HandleFunc("DELETE /api/me/domains/{host}", s.authed(s.deleteDomain))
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

func (s *Server) domainOut(d store.Domain) api.Domain {
	return api.Domain{Host: d.Host, FeedURL: s.domainURL(d), RecordName: recordPrefix + d.Host,
		RecordValue: "twtxter-verify=" + d.Token, VerifiedAt: d.VerifiedAt}
}

func (s *Server) listDomains(w http.ResponseWriter, r *http.Request) {
	ds, err := s.st.Domains(r.Context(), viewer(r).ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := []api.Domain{}
	for _, d := range ds {
		out = append(out, s.domainOut(d))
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
		s.problemFields(w, http.StatusConflict, "domain_taken", "That domain is already on this pod", "", map[string]string{"host": "Someone here already added it."})
		return
	} else if err != nil {
		s.fail(w, r, err)
		return
	}
	s.json(w, http.StatusCreated, s.domainOut(d))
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
			out := s.domainOut(d)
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
	}
	if err := s.reconcileDomains(ctx, d.UserID); errors.Is(err, store.ErrAliasTaken) {
		s.problem(w, http.StatusConflict, "domain_taken", "Another feed here has that address", "")
		return
	} else if err != nil {
		s.fail(w, r, err)
		return
	}
	s.json(w, http.StatusOK, s.domainOut(d))
}

func (s *Server) deleteDomain(w http.ResponseWriter, r *http.Request) {
	d, ok := s.ownDomain(w, r)
	if !ok {
		return
	}
	if err := s.dropDomain(r.Context(), d); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// dropDomain removes a domain: the feed stops listing it, and the pod
// stops knowing the feed by it.
func (s *Server) dropDomain(ctx context.Context, d store.Domain) error {
	if err := s.st.DeleteDomain(ctx, d.Host, d.UserID); err != nil {
		return err
	}
	if f, err := s.st.LocalFeed(ctx, d.UserID); err == nil {
		_ = s.st.RemoveAlias(ctx, f.ID, twtxt.NormalizeFeedURL(s.domainURL(d)))
	}
	return s.reconcileDomains(ctx, d.UserID)
}

// reconcileDomains makes a person's feed list their verified domains, and
// the pod know the feed by them.
func (s *Server) reconcileDomains(ctx context.Context, userID int64) error {
	ds, err := s.st.Domains(ctx, userID)
	if err != nil {
		return err
	}
	f, err := s.st.LocalFeed(ctx, userID)
	if err != nil {
		return err
	}
	var urls []string
	for _, d := range ds {
		if d.VerifiedAt == 0 {
			continue
		}
		u := s.domainURL(d)
		if err := s.st.AddAlias(ctx, f.ID, u, twtxt.NormalizeFeedURL(u)); err != nil {
			return err
		}
		urls = append(urls, u)
	}
	if err := s.sync.SetURLs(ctx, userID, urls); err != nil {
		return err
	}
	s.view.Invalidate()
	return nil
}

// caddyAsk tells Caddy which domains to get certificates for: the pod's
// own and verified custom domains. Only Caddy may ask: loopback or a
// trusted proxy, asking for itself. A request it relays carries forwarding
// headers, and comes from someone else.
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
	http.Error(w, "unknown domain", http.StatusNotFound)
}

// withDomains serves custom domains: their feed, the files beside it and
// nothing else. The app is never served on someone's own domain.
func (s *Server) withDomains(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, ok := normHost(r.Host)
		if !ok || host == s.podHost() {
			next.ServeHTTP(w, r)
			return
		}
		d, err := s.st.DomainByHost(r.Context(), host)
		if errors.Is(err, store.ErrNotFound) {
			next.ServeHTTP(w, r) // reached by address, or a name the admin set up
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
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		p := r.URL.Path
		dir := s.sync.FeedDir(u.ID)
		switch {
		case p == d.FeedPath:
			s.serveFile(w, r, dir+"/twtxt.txt")
		case path.Dir(p) == path.Dir(d.FeedPath) && siblingFile.MatchString(path.Base(p)):
			s.serveFile(w, r, dir+"/"+path.Base(p))
		default:
			http.Redirect(w, r, s.cfg.PublicURL+"/~"+u.Nick, http.StatusMovedPermanently)
		}
	})
}

// siblingFile is a file served beside a feed: an archive or the avatar.
var siblingFile = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]*\.(?:txt|png|jpg)$`)
