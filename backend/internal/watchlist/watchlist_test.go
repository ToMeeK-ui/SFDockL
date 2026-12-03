// SPDX-License-Identifier: MIT

package watchlist

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/plex"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/secret"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/xrel"
)

type src struct{ s config.Settings }

func (s *src) Settings() config.Settings { return s.s }

const showID = "ea2e63843733e"

// fakeXrel spielt xREL: Scene-Releases auf mehreren Seiten (je per Seiten), P2P auf einer.
type fakeXrel struct {
	mu    sync.Mutex
	scene []map[string]any
	p2p   []map[string]any
	per   int
	calls int
}

func (f *fakeXrel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	var list []map[string]any
	switch r.URL.Path {
	case "/release/ext_info.json":
		if r.URL.Query().Get("id") != showID {
			http.NotFound(w, r)
			return
		}
		list = f.scene
	case "/p2p/releases.json":
		list = f.p2p
	case "/search/ext_info.json":
		_ = json.NewEncoder(w).Encode(map[string]any{"results": []map[string]any{{"id": showID, "type": "tv", "title": "Severance",
			"link_href": "https://www.xrel.to/tv/226110/Severance.html", "uris": []string{"imdb:tt11280740"}}}})
		return
	default:
		http.NotFound(w, r)
		return
	}
	per := f.per
	if per == 0 {
		per = 100
	}
	page := 1
	fmt.Sscan(r.URL.Query().Get("page"), &page)
	pages := max(1, (len(list)+per-1)/per)
	lo, hi := min((page-1)*per, len(list)), min(page*per, len(list))
	_ = json.NewEncoder(w).Encode(map[string]any{"pagination": map[string]any{"current_page": page, "total_pages": pages}, "list": list[lo:hi]})
}

func scene(id, name string, season, episode int, english bool, t int64) map[string]any {
	return map[string]any{"id": id, "dirname": name, "link_href": "https://www.xrel.to/tv-nfo/1/" + id + ".html", "time": t,
		"tv_season": season, "tv_episode": episode, "video_type": "Web-Rip", "size": map[string]any{"number": 900, "unit": "MB"},
		"flags": map[string]any{"english": english}}
}

func setup(t *testing.T, f *fakeXrel) (*Service, *store.Store, *src) {
	t.Helper()
	dir := t.TempDir()
	box, err := secret.LoadOrCreate(filepath.Join(dir, "secret.key"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dir, "sfdockl.db"), box)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	xr := xrel.New("test")
	xr.Base = srv.URL
	s := &src{s: config.Defaults()}
	w := New(st, s, xr, plex.New(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	return w, st, s
}

func addJob(t *testing.T, st *store.Store, name string, status store.Status) {
	t.Helper()
	j, err := st.CreateJob(context.Background(), store.NewJob{Name: name, SFDL: []byte("x")})
	if err != nil {
		t.Fatal(err)
	}
	j.Status = status
	if err := st.SaveJob(context.Background(), j); err != nil {
		t.Fatal(err)
	}
}

func states(se Season) string {
	var b []string
	for _, e := range se.Episodes {
		b = append(b, fmt.Sprintf("%d:%s", e.Episode, e.State))
	}
	return strings.Join(b, " ")
}

func TestWatchlist(t *testing.T) {
	f := &fakeXrel{per: 2}
	// Staffel 1: E01–E03 in 1080p deutsch, E03 auch englisch; E04 nur in 720p. Staffel 2: E01 und Staffelpaket.
	f.scene = []map[string]any{
		scene("a1", "Severance.S02.German.DL.1080p.WEB.h264-GRP", 2, 0, false, 900),
		scene("a2", "Severance.S02E01.German.DL.1080p.WEB.h264-GRP", 2, 1, false, 800),
		scene("a3", "Severance.S01E04.German.720p.WEB.h264-GRP", 1, 4, false, 700),
		scene("a4", "Severance.S01E03.1080p.WEB.h264-ENG", 1, 3, true, 600),
		scene("a5", "Severance.S01E03.German.DL.1080p.WEB.h264-GRP", 1, 3, false, 500),
		scene("a6", "Severance.S01E02.German.DL.1080p.WEB.h264-GRP", 1, 2, false, 400),
		scene("a7", "Severance.S01E01.German.DL.1080p.WEB.h264-GRP", 1, 1, false, 300),
	}
	f.p2p = []map[string]any{{"id": "p1", "dirname": "Severance.S02E02.German.DL.1080p.ATVP.WEB.H264-P2PGRP", "pub_time": 1000,
		"main_lang": "german", "size_mb": 2000, "category": map[string]any{"sub_cat": "HD-1080p"}, "tv_season": 2, "tv_episode": 2}}
	w, st, s := setup(t, f)
	ctx := context.Background()

	res, err := w.xr.Search(ctx, false, "Severance", "tv")
	if err != nil || len(res) != 1 || res[0].IMDb != "tt11280740" {
		t.Fatalf("Suche: %+v %v", res, err)
	}
	sh := &store.WatchShow{ExtID: showID, Title: "Severance", Link: res[0].Link, Res: 1080, Lang: "german"}
	if err := st.AddShow(ctx, sh); err != nil {
		t.Fatal(err)
	}
	if err := st.AddShow(ctx, &store.WatchShow{ExtID: showID, Title: "x"}); err != store.ErrExists {
		t.Fatalf("doppelt: %v", err)
	}
	// Geladen: S01E01 fertig, S01E02 in der Warteschlange; ein fremder Job zählt nicht.
	addJob(t, st, "Severance.S01E01.German.DL.1080p.WEB.h264-GRP", store.StatusDone)
	addJob(t, st, "Severance.S01E02.German.DL.720p.WEB.h264-OTHER", store.StatusQueued)
	addJob(t, st, "Other.Show.S01E03.German.1080p.WEB.h264-GRP", store.StatusDone)

	var sent []string
	w.Telegram = func(text func(lang string) string) { sent = append(sent, text("de")) }
	var found []Found
	w.MQTT = func(f Found) { found = append(found, f) }
	var hooked []Found
	w.Webhook = func(f Found) { hooked = append(hooked, f) }
	f.calls = 0 // die Suche zählt nicht
	w.refresh(ctx, 0)
	if f.calls != 5 { // 4 Seiten Scene (je 2), 1 Seite P2P
		t.Fatalf("%d Abfragen", f.calls)
	}
	o, err := w.Overview(ctx)
	if err != nil {
		t.Fatal(err)
	}
	v := o.Shows[0]
	if !v.Synced || v.Releases != 8 || len(v.Seasons) != 2 {
		t.Fatalf("Serie %+v", v)
	}
	if got := states(v.Seasons[0]); got != "1:have 2:queue 3:missing 4:none" {
		t.Fatalf("Staffel 1: %s", got)
	}
	if rel := v.Seasons[0].Episodes[2].Releases; len(rel) != 1 || rel[0].Dirname != "Severance.S01E03.German.DL.1080p.WEB.h264-GRP" {
		t.Fatalf("E03: %+v (nur deutsch in 1080p)", rel)
	}
	if got := states(v.Seasons[1]); got != "1:missing 2:missing" || len(v.Seasons[1].Packs) != 1 {
		t.Fatalf("Staffel 2: %s, Pakete %+v", got, v.Seasons[1].Packs)
	}
	if v.Missing != 3 || v.Have != 2 || v.Total != 6 {
		t.Fatalf("Zahlen: %d fehlen, %d da, %d gesamt", v.Missing, v.Have, v.Total)
	}
	if len(sent) != 0 || len(found) != 0 {
		t.Fatalf("Meldung beim ersten Abruf: %v %v", sent, found)
	}

	// Ohne P2P fällt S02E02 weg.
	s.s.Watchlist.P2P = false
	o, _ = w.Overview(ctx)
	if got := states(o.Shows[0].Seasons[1]); got != "1:missing" {
		t.Fatalf("ohne P2P: %s", got)
	}
	s.s.Watchlist.P2P = true

	// Neue Folge: nur die erste Seite wird gefragt (bis zum ersten bekannten Release), dann Telegram.
	f.mu.Lock()
	f.scene = append([]map[string]any{
		scene("b1", "Severance.S02E03.German.DL.1080p.WEB.h264-GRP", 2, 3, false, 1100),
		scene("b2", "Severance.S02E03.German.DL.720p.WEB.h264-GRP", 2, 3, false, 1101),
	}, f.scene...)
	f.calls = 0
	f.mu.Unlock()
	w.refresh(ctx, -1)
	if f.calls != 3 { // Scene Seite 1 (neu), Seite 2 (trifft Bekanntes), P2P Seite 1
		t.Fatalf("%d Abfragen beim zweiten Mal", f.calls)
	}
	if len(sent) != 1 || !strings.Contains(sent[0], "Neu bei xREL") || !strings.Contains(sent[0], "S02E03 · <code>Severance.S02E03.German.DL.1080p.WEB.h264-GRP</code>") ||
		strings.Contains(sent[0], "720p") {
		t.Fatalf("Telegram: %q", sent)
	}
	if len(found) != 1 || found[0].Event != "watchlist" || found[0].Show != "Severance" || found[0].Count != 1 ||
		found[0].Releases[0] != (FoundRel{Episode: "S02E03", Name: "Severance.S02E03.German.DL.1080p.WEB.h264-GRP", Link: "https://www.xrel.to/tv-nfo/1/b1.html"}) {
		t.Fatalf("MQTT: %+v", found)
	}
	if len(hooked) != 0 {
		t.Fatalf("Webhook ohne Schalter: %+v", hooked)
	}

	// Telegram aus, MQTT und Webhook an: nur die Ereignisse.
	s.s.Watchlist.Telegram, s.s.Watchlist.Webhook = false, true
	f.mu.Lock()
	f.scene = append([]map[string]any{scene("c1", "Severance.S02E04.German.DL.1080p.WEB.h264-GRP", 2, 4, false, 1200)}, f.scene...)
	f.mu.Unlock()
	w.refresh(ctx, -1)
	if len(sent) != 1 || len(found) != 2 || found[1].Releases[0].Episode != "S02E04" || len(hooked) != 1 || hooked[0].Show != "Severance" {
		t.Fatalf("nur MQTT und Webhook: %q %+v %+v", sent, found, hooked)
	}
	s.s.Watchlist.Telegram, s.s.Watchlist.Webhook = true, false

	// Geladene Staffel (Paket) deckt alle Folgen der Staffel.
	addJob(t, st, "Severance.S02.German.DL.1080p.WEB.h264-GRP", store.StatusDone)
	o, _ = w.Overview(ctx)
	if got := states(o.Shows[0].Seasons[1]); got != "1:have 2:have 3:have 4:have" {
		t.Fatalf("Staffelpaket: %s", got)
	}

	// Filter ändern: jede Qualität → E04 fehlt jetzt auch.
	if err := st.SetShowFilter(ctx, sh.ID, 0, ""); err != nil {
		t.Fatal(err)
	}
	o, _ = w.Overview(ctx)
	if got := states(o.Shows[0].Seasons[0]); got != "1:have 2:queue 3:missing 4:missing" {
		t.Fatalf("ohne Filter: %s", got)
	}
	if err := st.DeleteShow(ctx, sh.ID); err != nil {
		t.Fatal(err)
	}
	if o, _ = w.Overview(ctx); len(o.Shows) != 0 {
		t.Fatalf("nach Löschen: %+v", o.Shows)
	}
}

func TestRefreshLimited(t *testing.T) {
	f := &fakeXrel{}
	w, st, _ := setup(t, f)
	ctx := context.Background()
	sh := &store.WatchShow{ExtID: showID, Title: "Severance"}
	if err := st.AddShow(ctx, sh); err != nil {
		t.Fatal(err)
	}
	w.xr.PerHour = 1
	w.refresh(ctx, sh.ID) // erste Abfrage geht, die P2P-Abfrage stößt an die Grenze
	got, _ := st.Show(ctx, sh.ID)
	if got.Synced || got.Error != "limit" {
		t.Fatalf("%+v", got)
	}
	o, _ := w.Overview(ctx)
	if o.Error != "limit" {
		t.Fatalf("Übersicht: %+v", o)
	}
}
