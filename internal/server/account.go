package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter-web/internal/auth"
	"git.mills.io/fastidious/twtxter-web/internal/store"
	"git.mills.io/fastidious/twtxter-web/internal/view"
	"git.mills.io/fastidious/twtxter/avatar"
	"git.mills.io/fastidious/twtxter/twtxt"
)

func (s *Server) pod() api.Pod {
	return api.Pod{Name: s.cfg.Name, URL: s.cfg.PublicURL, Version: s.version, Passkeys: s.webauthn != nil, OpenReading: s.openReading.Load()}
}

func (s *Server) apiUser(u store.User, own store.Feed) *api.User {
	url := own.URL // the pod's address, or a custom domain made main
	if url == "" {
		url = s.feedURL(u.Nick)
	}
	quota := u.InviteQuota
	if u.IsAdmin {
		quota = -1
	}
	out := &api.User{
		ID: u.ID, Nick: u.Nick, IsAdmin: u.IsAdmin, InviteQuota: quota,
		Feed: api.FeedRef{ID: own.ID, URL: url, Nick: u.Nick, Handle: view.HostOf(url), ColorSeed: avatar.Seed(url), Sub: "own", Local: true},
	}
	if own.Avatar != "" {
		out.Feed.Avatar = view.AvatarPath(own)
	}
	return out
}

// ownFeed is the user's feed, which the pod serves (and which every
// account gets, including those made before there were feeds).
func (s *Server) ownFeed(ctx context.Context, u store.User) (store.Feed, error) {
	f, err := s.st.LocalFeed(ctx, u.ID)
	if errors.Is(err, store.ErrNotFound) {
		url := s.feedURL(u.Nick)
		f, err = s.st.EnsureLocalFeed(ctx, u.ID, url, twtxt.NormalizeFeedURL(url), u.Nick, s.now())
		if err == nil && s.view != nil {
			s.view.Invalidate()
		}
		if err == nil {
			// The feed answers from the moment they join.
			if err = s.sync.EnsureFeedFile(ctx, u.ID); err == nil {
				f, err = s.st.LocalFeed(ctx, u.ID)
			}
		}
	}
	return f, err
}

func (s *Server) getSession(w http.ResponseWriter, r *http.Request) {
	s.writeSession(w, r, http.StatusOK)
}

// writeSession answers with what the client needs to know on load.
func (s *Server) writeSession(w http.ResponseWriter, r *http.Request, status int) {
	out := api.Session{Pod: s.pod()}
	if u := viewer(r); u != nil {
		// Fresh, since quota and admin can change behind the session.
		fresh, err := s.st.UserByID(r.Context(), u.ID)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		set, err := s.settings(r, u.ID)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		own, err := s.ownFeed(r.Context(), fresh)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		out.User, out.Settings = s.apiUser(fresh, own), &set
	} else {
		n, err := s.st.CountUsers(r.Context())
		if err != nil {
			s.fail(w, r, err)
			return
		}
		out.SetupNeeded = n == 0
	}
	s.json(w, status, out)
}

// newAccount checks a nick and password someone chose, answering 422 with
// what's wrong with each, and hashes the password.
func (s *Server) newAccount(w http.ResponseWriter, nick, pw string) (string, string, bool) {
	fields := map[string]string{}
	nick, err := auth.NormalizeNick(nick)
	if err != nil {
		fields["nick"] = err.Error()
	}
	if err := auth.CheckNewPassword(pw); err != nil {
		fields["password"] = err.Error()
	}
	if len(fields) > 0 {
		s.problemFields(w, http.StatusUnprocessableEntity, "invalid", "Check the form", "", fields)
		return "", "", false
	}
	hash, err := auth.HashPassword(pw)
	if err != nil {
		s.problem(w, http.StatusInternalServerError, "internal", "Something went wrong", "")
		return "", "", false
	}
	return nick, hash, true
}

func (s *Server) setup(w http.ResponseWriter, r *http.Request) {
	var req api.SetupRequest
	if !s.decode(w, r, &req) {
		return
	}
	nick, hash, ok := s.newAccount(w, req.Nick, req.Password)
	if !ok {
		return
	}
	u, err := s.st.Setup(r.Context(), auth.HashToken(strings.TrimSpace(req.Token)), nick, hash)
	switch {
	case errors.Is(err, store.ErrSetupDone):
		s.problem(w, http.StatusConflict, "setup_done", "Already set up", "This pod already has an admin. Sign in instead.")
		return
	case errors.Is(err, store.ErrSetupToken):
		s.problem(w, http.StatusForbidden, "bad_token", "Setup link not valid",
			"This setup link isn't valid any more. Restart the pod for a new one: it's in the pod's log.")
		return
	case err != nil:
		s.fail(w, r, err)
		return
	}
	s.log.Info("first admin created", "nick", u.Nick)
	s.signedIn(w, r, u)
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var req api.LoginRequest
	if !s.decode(w, r, &req) {
		return
	}
	bad := func() {
		s.problem(w, http.StatusUnauthorized, "bad_credentials", "Not signed in", "That nick and password don't match.")
	}
	u, err := s.st.UserByNick(r.Context(), strings.ToLower(strings.TrimSpace(req.Nick)))
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		s.fail(w, r, err)
		return
	}
	if err != nil || u.Disabled || u.PasswordHash == "" {
		auth.Waste(req.Password)
		bad()
		return
	}
	ok, stale, err := auth.CheckPassword(u.PasswordHash, req.Password)
	if err != nil || !ok {
		bad()
		return
	}
	if stale {
		if hash, err := auth.HashPassword(req.Password); err == nil {
			_ = s.st.SetPassword(r.Context(), u.ID, hash)
		}
	}
	s.signedIn(w, r, u)
}

// signedIn starts a session for u and answers with it.
func (s *Server) signedIn(w http.ResponseWriter, r *http.Request, u store.User) {
	if err := s.startSession(w, r, u); err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeSession(w, r, http.StatusOK)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if h := state(r).tokenHash; h != nil {
		if err := s.st.DeleteSession(r.Context(), h); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	s.clearCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

// Invites.

// inviteProblem explains why an invite can't be used.
func (s *Server) inviteProblem(w http.ResponseWriter, status string) {
	switch status {
	case store.InviteUsed:
		s.problem(w, http.StatusGone, "invite_used", "Invite used", "This invite has been used. Ask whoever sent it for a new one.")
	case store.InviteRevoked:
		s.problem(w, http.StatusGone, "invite_revoked", "Invite withdrawn", "This invite was withdrawn. Ask whoever sent it for a new one.")
	case store.InviteExpired:
		s.problem(w, http.StatusGone, "invite_expired", "Invite expired", "This invite has expired. Ask whoever sent it for a new one.")
	default:
		s.problem(w, http.StatusNotFound, "invite_invalid", "No such invite", "This invite link isn't right. Check it was copied whole.")
	}
}

func (s *Server) inviteInfo(w http.ResponseWriter, r *http.Request) {
	inv, err := s.st.InviteByCode(r.Context(), auth.HashToken(r.PathValue("code")))
	if errors.Is(err, store.ErrNotFound) {
		s.inviteProblem(w, "")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if st := inv.Status(s.now()); st != store.InviteOpen {
		s.inviteProblem(w, st)
		return
	}
	s.json(w, http.StatusOK, api.InviteInfo{Inviter: inv.Inviter, ExpiresAt: inv.ExpiresAt.UnixMilli(), Pod: s.pod()})
}

func (s *Server) join(w http.ResponseWriter, r *http.Request) {
	var req api.JoinRequest
	if !s.decode(w, r, &req) {
		return
	}
	codeHash := auth.HashToken(strings.TrimSpace(req.Code))
	// Say what's wrong with the invite before asking for a better nick.
	inv, err := s.st.InviteByCode(r.Context(), codeHash)
	if err == nil && inv.Status(s.now()) != store.InviteOpen {
		s.inviteProblem(w, inv.Status(s.now()))
		return
	} else if errors.Is(err, store.ErrNotFound) {
		s.inviteProblem(w, "")
		return
	} else if err != nil {
		s.fail(w, r, err)
		return
	}
	nick, hash, ok := s.newAccount(w, req.Nick, req.Password)
	if !ok {
		return
	}
	u, err := s.st.Join(r.Context(), codeHash, nick, hash)
	switch {
	case errors.Is(err, store.ErrNickTaken):
		s.problemFields(w, http.StatusConflict, "nick_taken", "Nick taken", "", map[string]string{"nick": "Someone here already has this nick."})
		return
	case errors.Is(err, store.ErrInviteInvalid):
		s.inviteProblem(w, store.InviteUsed)
		return
	case err != nil:
		s.fail(w, r, err)
		return
	}
	s.log.Info("account created", "nick", u.Nick, "invited_by", inv.Inviter)
	s.signedIn(w, r, u)
}

func (s *Server) apiInvite(inv store.Invite) api.Invite {
	out := api.Invite{ID: inv.ID, Status: inv.Status(s.now()), CreatedAt: inv.CreatedAt.UnixMilli(), ExpiresAt: inv.ExpiresAt.UnixMilli(), UsedBy: inv.UsedBy}
	if !inv.UsedAt.IsZero() {
		out.UsedAt = inv.UsedAt.UnixMilli()
	}
	return out
}

func (s *Server) listInvites(w http.ResponseWriter, r *http.Request) {
	u, err := s.st.UserByID(r.Context(), viewer(r).ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	invs, err := s.st.InvitesBy(r.Context(), u.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := api.Invites{Items: make([]api.Invite, 0, len(invs)), Left: u.InviteQuota}
	if u.IsAdmin {
		out.Left = -1
	}
	for _, inv := range invs {
		out.Items = append(out.Items, s.apiInvite(inv))
	}
	s.json(w, http.StatusOK, out)
}

func (s *Server) createInvite(w http.ResponseWriter, r *http.Request) {
	u, err := s.st.UserByID(r.Context(), viewer(r).ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	code, hash := auth.NewInviteCode()
	inv, err := s.st.CreateInvite(r.Context(), hash, u, s.now().Add(api.InviteDays*24*time.Hour))
	if errors.Is(err, store.ErrNoQuota) {
		s.problem(w, http.StatusForbidden, "no_invites", "No invites left", "You have no invites left. An admin can give you more.")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := s.apiInvite(inv)
	out.URL = s.cfg.PublicURL + "/join/" + code
	s.json(w, http.StatusCreated, out)
}

func (s *Server) revokeInvite(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		s.problem(w, http.StatusNotFound, "not_found", "No such invite", "")
		return
	}
	u, err := s.st.UserByID(r.Context(), viewer(r).ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.st.RevokeInvite(r.Context(), id, u); errors.Is(err, store.ErrNotFound) {
		s.problem(w, http.StatusNotFound, "not_found", "No such invite", "That invite is used, expired or already withdrawn.")
		return
	} else if err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Password and settings.

func (s *Server) putPassword(w http.ResponseWriter, r *http.Request) {
	var req api.PasswordRequest
	if !s.decode(w, r, &req) {
		return
	}
	u, err := s.st.UserByID(r.Context(), viewer(r).ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if ok, _, _ := auth.CheckPassword(u.PasswordHash, req.Current); !ok {
		s.problemFields(w, http.StatusForbidden, "bad_credentials", "Wrong password", "", map[string]string{"current": "That isn't your current password."})
		return
	}
	if err := auth.CheckNewPassword(req.New); err != nil {
		s.problemFields(w, http.StatusUnprocessableEntity, "invalid", "Check the form", "", map[string]string{"new": err.Error()})
		return
	}
	hash, err := auth.HashPassword(req.New)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.st.SetPassword(r.Context(), u.ID, hash); err != nil {
		s.fail(w, r, err)
		return
	}
	if _, err := s.st.DeleteSessions(r.Context(), u.ID, state(r).tokenHash); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DefaultSettings are a new account's.
var DefaultSettings = api.Settings{
	Theme: "twtxter", Mode: "auto", Timeline: "chronological", ThreadView: "tree",
	MarkRead: "on-select", ShowDomain: "always", HoldSeconds: 0, SoftLimit: 0,
}

func (s *Server) settings(r *http.Request, userID int64) (api.Settings, error) {
	return s.settingsOf(r.Context(), userID)
}

func (s *Server) settingsOf(ctx context.Context, userID int64) (api.Settings, error) {
	set := DefaultSettings
	b, err := s.st.Settings(ctx, userID)
	if errors.Is(err, store.ErrNotFound) {
		return set, nil
	}
	if err != nil {
		return set, err
	}
	err = json.Unmarshal(b, &set)
	return set, err
}

var settingChoices = map[string][]string{
	"theme":      {"twtxter", "catppuccin", "tokyonight", "gruvbox"},
	"mode":       {"auto", "dark", "light"},
	"timeline":   {"chronological", "grouped"},
	"threadView": {"tree", "flat"},
	"markRead":   {"on-select", "explicit"},
	"showDomain": {"always", "ambiguous", "never"},
}

func oneOf(v string, choices []string) bool {
	for _, c := range choices {
		if v == c {
			return true
		}
	}
	return false
}

// putSettings changes the settings the body names, keeping the rest.
func (s *Server) putSettings(w http.ResponseWriter, r *http.Request) {
	u := viewer(r)
	set, err := s.settings(r, u.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !s.decode(w, r, &set) {
		return
	}
	fields := map[string]string{}
	for k, v := range map[string]string{"theme": set.Theme, "mode": set.Mode, "timeline": set.Timeline, "threadView": set.ThreadView, "markRead": set.MarkRead, "showDomain": set.ShowDomain} {
		if !oneOf(v, settingChoices[k]) {
			fields[k] = "One of " + strings.Join(settingChoices[k], ", ") + "."
		}
	}
	if set.HoldSeconds < 0 || set.HoldSeconds > 3600 {
		fields["holdSeconds"] = "From 0 to 3600."
	}
	if set.SoftLimit < 0 || set.SoftLimit > 100000 {
		fields["softLimit"] = "From 0 to 100000."
	}
	if len(fields) > 0 {
		s.problemFields(w, http.StatusUnprocessableEntity, "invalid", "Unknown setting", "", fields)
		return
	}
	b, _ := json.Marshal(set)
	if err := s.st.PutSettings(r.Context(), u.ID, b); err != nil {
		s.fail(w, r, err)
		return
	}
	s.json(w, http.StatusOK, set)
}
