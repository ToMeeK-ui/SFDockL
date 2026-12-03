// SPDX-License-Identifier: MIT

package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/xrel"
)

// watchOn: Watchlist verfügbar (in main verdrahtet)?
func (s *Server) watchOn(w http.ResponseWriter) bool {
	if s.Watch == nil {
		fail(w, http.StatusServiceUnavailable, "watch_off")
		return false
	}
	return true
}

// GET /api/v1/watchlist: alle Serien mit fehlenden Folgen.
func (s *Server) watchList(w http.ResponseWriter, r *http.Request) {
	if !s.watchOn(w) {
		return
	}
	o, err := s.Watch.Overview(r.Context())
	if err != nil {
		s.storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, o)
}

// GET /api/v1/watchlist/search?q=: Serien bei xREL suchen.
func (s *Server) watchSearch(w http.ResponseWriter, r *http.Request) {
	if !s.watchOn(w) {
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if len([]rune(q)) < 2 || len(q) > 100 {
		writeJSON(w, http.StatusOK, []xrel.Title{})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	list, err := s.m.Xrel().Search(ctx, s.m.Settings().Sort.XrelAlternate, q, "tv")
	if err != nil {
		if errors.Is(err, xrel.ErrLimited) {
			fail(w, http.StatusTooManyRequests, "xrel_limit")
			return
		}
		s.log.Warn("Watchlist: xREL search failed", "err", err)
		fail(w, http.StatusBadGateway, "xrel_failed")
		return
	}
	if list == nil {
		list = []xrel.Title{}
	}
	writeJSON(w, http.StatusOK, list)
}

type watchIn struct {
	ExtID string `json:"ext_id"`
	Title string `json:"title"`
	Link  string `json:"link"`
	IMDb  string `json:"imdb"`
	Res   int    `json:"res"`
	Lang  string `json:"lang"`
}

func (in *watchIn) valid() bool {
	in.Title, in.ExtID, in.Lang = strings.TrimSpace(in.Title), strings.TrimSpace(in.ExtID), strings.TrimSpace(in.Lang)
	if !strings.HasPrefix(in.Link, "https://www.xrel.to/") && !strings.HasPrefix(in.Link, "https://xrel.to/") {
		in.Link = ""
	}
	if in.IMDb != "" && !xrel.ValidIMDb(in.IMDb) {
		in.IMDb = ""
	}
	return in.ExtID != "" && len(in.ExtID) <= 32 && strings.Trim(strings.ToLower(in.ExtID), "0123456789abcdef") == "" &&
		in.Title != "" && len([]rune(in.Title)) <= 200 && validFilter(in.Res, in.Lang)
}

func validFilter(res int, lang string) bool {
	return (res == 0 || res == 720 || res == 1080 || res == 2160) && (lang == "" || lang == "german" || lang == "english")
}

// POST /api/v1/watchlist: Serie aufnehmen.
func (s *Server) watchAdd(w http.ResponseWriter, r *http.Request) {
	if !s.watchOn(w) {
		return
	}
	var in watchIn
	if !readJSON(w, r, &in) {
		return
	}
	if !in.valid() {
		fail(w, http.StatusBadRequest, "bad_request", "detail", "ext_id, title, res or lang")
		return
	}
	sh := &store.WatchShow{ExtID: in.ExtID, Title: in.Title, Link: in.Link, IMDb: in.IMDb, Res: in.Res, Lang: in.Lang}
	if err := s.st.AddShow(r.Context(), sh); err != nil {
		if errors.Is(err, store.ErrExists) {
			fail(w, http.StatusConflict, "watch_exists")
			return
		}
		s.storeErr(w, err)
		return
	}
	s.Watch.Kick(sh.ID)
	writeJSON(w, http.StatusCreated, sh)
}

// PATCH /api/v1/watchlist/{id}: Auflösung und Sprache ändern.
func (s *Server) watchPatch(w http.ResponseWriter, r *http.Request) {
	if !s.watchOn(w) {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Res  int    `json:"res"`
		Lang string `json:"lang"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !validFilter(in.Res, in.Lang) {
		fail(w, http.StatusBadRequest, "bad_request", "detail", "res or lang")
		return
	}
	if err := s.st.SetShowFilter(r.Context(), id, in.Res, in.Lang); err != nil {
		s.storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// DELETE /api/v1/watchlist/{id}: Serie von der Watchlist nehmen.
func (s *Server) watchDelete(w http.ResponseWriter, r *http.Request) {
	if !s.watchOn(w) {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.st.DeleteShow(r.Context(), id); err != nil {
		s.storeErr(w, err)
		return
	}
	s.Watch.Forget(id)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// POST /api/v1/watchlist/refresh: xREL jetzt fragen (alle Serien oder ?id=).
func (s *Server) watchRefresh(w http.ResponseWriter, r *http.Request) {
	if !s.watchOn(w) {
		return
	}
	if !s.m.Settings().Watchlist.Enabled {
		fail(w, http.StatusConflict, "watch_disabled")
		return
	}
	s.Watch.Forget(0)
	s.Watch.Kick(-1)
	writeJSON(w, http.StatusAccepted, map[string]bool{"ok": true})
}
