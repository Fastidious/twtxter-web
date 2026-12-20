package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter-web/internal/pod"
	"git.mills.io/fastidious/twtxter-web/internal/store"
)

// When the pod archives the feeds of the people here, which its admins set
// on the admin page. pod.Archiving has the defaults.

// archivesKey holds an api.ArchiveSettings in pod_kv, once an admin
// changed them.
const archivesKey = "archives"

// minArchivePast is the smallest limit a feed may have, as in twtxter.
const minArchivePast = 10

func (s *Server) loadArchiving(ctx context.Context) error {
	v, err := s.st.KV(ctx, archivesKey)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	var a api.ArchiveSettings
	if err := json.Unmarshal(v, &a); err != nil {
		return err
	}
	s.sync.SetArchiving(pod.Archiving(a))
	return nil
}

func (s *Server) adminArchives(w http.ResponseWriter, r *http.Request) {
	s.json(w, http.StatusOK, api.ArchiveSettings(s.sync.Archiving()))
}

func (s *Server) setArchives(w http.ResponseWriter, r *http.Request) {
	var req api.ArchiveSettings
	if !s.decode(w, r, &req) {
		return
	}
	fields := map[string]string{}
	if req.Past < minArchivePast {
		fields["past"] = "At least 10."
	}
	if req.Keep < 1 {
		fields["keep"] = "At least 1."
	} else if req.Keep >= req.Past {
		fields["keep"] = "Fewer than the number to archive past."
	}
	if len(fields) > 0 {
		s.problemFields(w, http.StatusUnprocessableEntity, "bad_archives", "Those numbers don't work", "", fields)
		return
	}
	b, _ := json.Marshal(req)
	if err := s.st.SetKV(r.Context(), archivesKey, b); err != nil {
		s.fail(w, r, err)
		return
	}
	s.sync.SetArchiving(pod.Archiving(req))
	s.log.Info("archives", "on", req.On, "past", req.Past, "keep", req.Keep, "by", viewer(r).Nick)
	s.json(w, http.StatusOK, req)
}
