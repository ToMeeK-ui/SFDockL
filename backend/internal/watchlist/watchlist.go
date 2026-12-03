// SPDX-License-Identifier: MIT

// Package watchlist beobachtet Serien bei xREL und zeigt, welche Folgen noch fehlen: Eine Folge
// gilt als vorhanden, wenn SFDockL sie geladen hat (oder gerade lädt) oder wenn sie in Plex liegt.
// Geladen wird nichts von selbst. An xREL gehen nur die ID der Serie und der Suchbegriff.
package watchlist

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/i18n"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/plex"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/tmdb"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/xrel"
)

// Zustand einer Folge.
const (
	Have    = "have"    // von SFDockL geladen
	Plex    = "plex"    // liegt in Plex
	Queue   = "queue"   // steht in der Warteschlange
	Missing = "missing" // fehlt, es gibt ein passendes Release
	None    = "none"    // fehlt, aber noch kein Release in der gewünschten Qualität/Sprache
)

// maxPages: so viele Seiten (je 100 Releases) holt ein Abruf höchstens je Bereich.
const maxPages = 20

// plexTTL: so lange gilt die Folgenliste aus Plex.
const plexTTL = 10 * time.Minute

// Source liefert die Einstellungen (jobs.Manager).
type Source interface {
	Settings() config.Settings
}

// Service ist die Watchlist.
type Service struct {
	st  *store.Store
	src Source
	xr  *xrel.Client
	px  *plex.Client
	log *slog.Logger

	// Telegram schickt eine Nachricht an die freigegebenen Chats (nil = aus). text baut sie in der Sprache lang.
	Telegram func(text func(lang string) string)
	// MQTT schickt das Ereignis an <topic>/event (nil = aus).
	MQTT func(f Found)
	// Webhook schickt das Ereignis an den Webhook (nil = aus).
	Webhook func(f Found)

	kick chan int64

	mu      sync.Mutex
	busy    bool
	lastRun time.Time
	lastErr string
	plexes  map[int64]plexShow
}

type plexShow struct {
	at    time.Time
	found bool
	eps   map[[2]int]int // Staffel, Folge → Auflösung
	err   bool
}

// New legt die Watchlist an. xr und px sind dieselben Clients wie bei den Jobs (eine Grenze für xREL).
func New(st *store.Store, src Source, xr *xrel.Client, px *plex.Client, log *slog.Logger) *Service {
	if log == nil {
		log = slog.Default()
	}
	return &Service{st: st, src: src, xr: xr, px: px, log: log, kick: make(chan int64, 16), plexes: map[int64]plexShow{}}
}

// Kick fragt xREL sofort nach einer Serie (id) oder nach allen fälligen (0) bzw. allen (-1).
func (w *Service) Kick(id int64) {
	select {
	case w.kick <- id:
	default:
	}
}

// Run fragt xREL regelmäßig, bis ctx endet.
func (w *Service) Run(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case id := <-w.kick:
			w.refresh(ctx, id)
		case <-t.C:
			w.refresh(ctx, 0)
		}
	}
}

// refresh fragt xREL: id > 0 nur diese Serie, 0 alle fälligen, -1 alle.
func (w *Service) refresh(ctx context.Context, id int64) {
	s := w.src.Settings()
	if !s.Watchlist.Enabled {
		return
	}
	shows, err := w.st.Shows(ctx)
	if err != nil || len(shows) == 0 {
		return
	}
	every := time.Duration(max(s.Watchlist.Hours, 1)) * time.Hour
	var todo []*store.WatchShow
	for _, sh := range shows {
		switch {
		case id > 0 && sh.ID == id, id < 0, id == 0 && time.Since(sh.Checked) >= every:
			todo = append(todo, sh)
		}
	}
	if len(todo) == 0 {
		return
	}
	w.mu.Lock()
	w.busy = true
	w.mu.Unlock()
	var lastErr string
	for _, sh := range todo {
		if ctx.Err() != nil {
			break
		}
		if err := w.refreshShow(ctx, sh, s); err != nil {
			lastErr = errCode(err)
			w.log.Warn("Watchlist: xREL query failed", "show", sh.Title, "err", err)
			if errors.Is(err, xrel.ErrLimited) {
				break // Grenze erreicht: beim nächsten Durchlauf weiter
			}
		}
	}
	w.mu.Lock()
	w.busy, w.lastRun, w.lastErr = false, time.Now(), lastErr
	w.mu.Unlock()
}

func errCode(err error) string {
	switch {
	case errors.Is(err, xrel.ErrLimited):
		return "limit"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	}
	return "other"
}

// refreshShow holt neue Releases einer Serie (Scene und auf Wunsch P2P). Beim ersten Mal alle
// Seiten, danach nur bis zum ersten schon bekannten Release.
func (w *Service) refreshShow(ctx context.Context, sh *store.WatchShow, s config.Settings) error {
	known, err := w.st.KnownReleases(ctx, sh.ID)
	if err != nil {
		return err
	}
	var fresh []store.WatchRelease
	areas := []bool{false}
	if s.Watchlist.P2P {
		areas = append(areas, true)
	}
	var qerr error
	for _, p2p := range areas {
		for page := 1; page <= maxPages; page++ {
			qctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			pg, err := w.xr.Releases(qctx, s.Sort.XrelAlternate, sh.ExtID, p2p, page)
			cancel()
			if err != nil {
				qerr = err
				break
			}
			stop := false
			for _, r := range pg.List {
				if known[store.ReleaseKey(p2p, r.ID)] {
					stop = sh.Synced
					continue
				}
				known[store.ReleaseKey(p2p, r.ID)] = true
				fresh = append(fresh, toRelease(sh.ID, r))
			}
			if stop || len(pg.List) == 0 || page >= pg.Pages {
				break
			}
		}
		if qerr != nil {
			break
		}
	}
	added, err := w.st.AddReleases(ctx, fresh)
	if err != nil {
		return err
	}
	code := ""
	if qerr != nil {
		code = errCode(qerr)
	}
	if err := w.st.ShowChecked(ctx, sh.ID, qerr == nil, code); err != nil {
		return err
	}
	if len(added) > 0 {
		w.log.Info("Watchlist: new releases", "show", sh.Title, "count", len(added))
		if sh.Synced && (s.Watchlist.Telegram && w.Telegram != nil || s.Watchlist.MQTT && w.MQTT != nil || s.Watchlist.Webhook && w.Webhook != nil) {
			w.tell(ctx, sh, added, s)
		}
	}
	return qerr
}

// toRelease übernimmt ein Release von xREL. Fehlen Staffel/Folge, hilft der Name.
func toRelease(showID int64, r xrel.Rel) store.WatchRelease {
	out := store.WatchRelease{ShowID: showID, XrelID: r.ID, P2P: r.P2P, Dirname: r.Dirname, Season: r.Season, Episode: r.Episode,
		Lang: r.Lang, Link: r.Link, SizeMB: r.SizeMB, Time: r.Time}
	if out.Season == 0 {
		p := tmdb.Parse(r.Dirname)
		out.Season, out.Episode = p.Season, p.Episode
	}
	out.Res = plex.ReleaseRes(r.Dirname)
	if out.Res == 0 {
		out.Res = plex.ReleaseRes(strings.ReplaceAll(r.Video, "-", "."))
	}
	return out
}

// Found ist das Ereignis (MQTT, Webhook) zu neuen Releases von Folgen, die noch fehlen.
type Found struct {
	Event    string     `json:"event_type"` // immer watchlist
	ShowID   int64      `json:"show_id"`
	Show     string     `json:"show"`
	Count    int        `json:"count"`    // alle neuen Releases, releases hat höchstens 20
	Releases []FoundRel `json:"releases"` // neueste zuerst
}

// FoundRel ist ein Release in Found.
type FoundRel struct {
	Episode string `json:"episode"` // S01E02, bei Staffelpaketen S01
	Name    string `json:"name"`
	P2P     bool   `json:"p2p,omitempty"`
	Link    string `json:"link,omitempty"`
}

// tell meldet neue Releases von Folgen, die noch fehlen, per Telegram, MQTT und Webhook (je nach Einstellung).
func (w *Service) tell(ctx context.Context, sh *store.WatchShow, added []store.WatchRelease, s config.Settings) {
	v, err := w.view(ctx, sh, s, nil)
	if err != nil {
		return
	}
	missing := map[[2]int]bool{}
	for _, se := range v.Seasons {
		for _, e := range se.Episodes {
			if e.State == Missing {
				missing[[2]int{se.Season, e.Episode}] = true
			}
		}
		if se.Missing > 0 {
			missing[[2]int{se.Season, 0}] = true // Staffelpaket hilft
		}
	}
	var hit []store.WatchRelease
	for _, r := range added {
		if wanted(sh, r, s) && missing[[2]int{r.Season, r.Episode}] {
			hit = append(hit, r)
		}
	}
	if len(hit) == 0 {
		return
	}
	if s.Watchlist.Telegram && w.Telegram != nil {
		var lines []string
		for _, r := range hit[:min(len(hit), 5)] {
			lines = append(lines, fmt.Sprintf("%s · <code>%s</code>", epCode(r.Season, r.Episode), htmlEscape(r.Dirname)))
		}
		title, more := htmlEscape(sh.Title), len(hit)-len(lines)
		w.Telegram(func(lang string) string { return Message(lang, title, lines, more) })
	}
	f := Found{Event: "watchlist", ShowID: sh.ID, Show: sh.Title, Count: len(hit)}
	for _, r := range hit[:min(len(hit), 20)] {
		f.Releases = append(f.Releases, FoundRel{Episode: epCode(r.Season, r.Episode), Name: r.Dirname, P2P: r.P2P, Link: r.Link})
	}
	if s.Watchlist.MQTT && w.MQTT != nil {
		w.MQTT(f)
	}
	if s.Watchlist.Webhook && w.Webhook != nil {
		w.Webhook(f)
	}
}

func epCode(season, episode int) string {
	if episode <= 0 {
		return fmt.Sprintf("S%02d", season)
	}
	return fmt.Sprintf("S%02dE%02d", season, episode)
}

func htmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

// wanted: Release passt zu den Wünschen der Serie (Auflösung, Sprache, P2P).
func wanted(sh *store.WatchShow, r store.WatchRelease, s config.Settings) bool {
	if r.P2P && !s.Watchlist.P2P {
		return false
	}
	if sh.Res > 0 && r.Res != sh.Res {
		return false
	}
	if sh.Lang != "" && r.Lang != sh.Lang {
		return false
	}
	return r.Season > 0
}

// --- Übersicht ---

// Episode ist eine Folge in der Übersicht.
type Episode struct {
	Episode  int                  `json:"episode"`
	State    string               `json:"state"`
	Res      int                  `json:"res,omitempty"` // Auflösung in Plex
	Job      int64                `json:"job,omitempty"` // Job in SFDockL
	Releases []store.WatchRelease `json:"releases,omitempty"`
}

// Season ist eine Staffel in der Übersicht.
type Season struct {
	Season   int                  `json:"season"`
	Episodes []Episode            `json:"episodes"`
	Packs    []store.WatchRelease `json:"packs,omitempty"` // Staffelpakete in der gewünschten Qualität/Sprache
	Missing  int                  `json:"missing"`
	Have     int                  `json:"have"` // vorhanden oder in der Warteschlange
	Total    int                  `json:"total"`
}

// Show ist eine Serie in der Übersicht.
type Show struct {
	*store.WatchShow
	Seasons  []Season `json:"seasons"`
	Missing  int      `json:"missing"`
	Have     int      `json:"have"`
	Total    int      `json:"total"`
	Releases int      `json:"releases"` // gespeicherte Releases insgesamt
	InPlex   bool     `json:"in_plex"`
}

// Overview ist die ganze Watchlist.
type Overview struct {
	Enabled bool      `json:"enabled"`
	Busy    bool      `json:"busy"`
	LastRun time.Time `json:"last_run"`
	Error   string    `json:"error,omitempty"`
	Hours   int       `json:"hours"`
	PlexOn  bool      `json:"plex_on"`
	Shows   []Show    `json:"shows"`
}

// Overview baut die Übersicht aller Serien.
func (w *Service) Overview(ctx context.Context) (*Overview, error) {
	s := w.src.Settings()
	w.mu.Lock()
	o := &Overview{Enabled: s.Watchlist.Enabled, Busy: w.busy, LastRun: w.lastRun, Error: w.lastErr, Hours: s.Watchlist.Hours, PlexOn: plexOn(s)}
	w.mu.Unlock()
	shows, err := w.st.Shows(ctx)
	if err != nil {
		return nil, err
	}
	jobs, err := w.st.JobRefs(ctx)
	if err != nil {
		return nil, err
	}
	o.Shows = []Show{}
	for _, sh := range shows {
		v, err := w.view(ctx, sh, s, jobs)
		if err != nil {
			return nil, err
		}
		o.Shows = append(o.Shows, *v)
	}
	return o, nil
}

func plexOn(s config.Settings) bool {
	return s.Plex.Enabled && strings.TrimSpace(s.Plex.URL) != "" && strings.TrimSpace(s.Plex.Token) != ""
}

// have ist eine vorhandene Folge (oder Staffel, Episode 0).
type have struct {
	state string
	job   int64
	res   int
}

// view baut die Übersicht einer Serie. jobs = nil: selbst lesen.
func (w *Service) view(ctx context.Context, sh *store.WatchShow, s config.Settings, jobs []store.JobRef) (*Show, error) {
	rels, err := w.st.Releases(ctx, sh.ID)
	if err != nil {
		return nil, err
	}
	if jobs == nil {
		if jobs, err = w.st.JobRefs(ctx); err != nil {
			return nil, err
		}
	}
	v := &Show{WatchShow: sh, Seasons: []Season{}, Releases: len(rels)}
	got := map[[2]int]have{}
	put := func(k [2]int, h have) {
		// geladen vor Plex vor Warteschlange
		rank := map[string]int{Have: 3, Plex: 2, Queue: 1}
		if old, ok := got[k]; !ok || rank[h.state] > rank[old.state] {
			got[k] = h
		}
	}
	names := map[string]bool{}
	for _, r := range rels {
		names[strings.ToLower(r.Dirname)] = true
	}
	key := norm(sh.Title)
	for _, j := range jobs {
		season, episode, ok := jobEpisode(j, sh, key, names)
		if !ok {
			continue
		}
		st := Have
		if !j.Status.Finished() {
			st = Queue
		}
		put([2]int{season, episode}, have{state: st, job: j.ID})
	}
	if plexOn(s) {
		if ps := w.plexEpisodes(ctx, sh, s); ps.found {
			v.InPlex = true
			for k, res := range ps.eps {
				put(k, have{state: Plex, res: res})
			}
		}
	}
	// Alle Folgen, die xREL kennt (in jeder Qualität), dazu vorhandene.
	type bucket struct {
		eps   map[int][]store.WatchRelease // Folge → passende Releases
		packs []store.WatchRelease
	}
	seasons := map[int]*bucket{}
	sb := func(n int) *bucket {
		if seasons[n] == nil {
			seasons[n] = &bucket{eps: map[int][]store.WatchRelease{}}
		}
		return seasons[n]
	}
	for _, r := range rels {
		if r.Season <= 0 || (r.P2P && !s.Watchlist.P2P) {
			continue
		}
		b := sb(r.Season)
		ok := wanted(sh, r, s)
		if r.Episode <= 0 {
			if ok {
				b.packs = append(b.packs, r)
			}
			continue
		}
		if _, seen := b.eps[r.Episode]; !seen {
			b.eps[r.Episode] = nil
		}
		if ok {
			b.eps[r.Episode] = append(b.eps[r.Episode], r)
		}
	}
	for k := range got {
		if k[0] > 0 && k[1] > 0 {
			if _, seen := sb(k[0]).eps[k[1]]; !seen {
				sb(k[0]).eps[k[1]] = nil
			}
		}
	}
	nums := make([]int, 0, len(seasons))
	for n := range seasons {
		nums = append(nums, n)
	}
	sort.Ints(nums)
	for _, n := range nums {
		b := seasons[n]
		se := Season{Season: n, Episodes: []Episode{}}
		pack, hasPack := got[[2]int{n, 0}]
		eps := make([]int, 0, len(b.eps))
		for e := range b.eps {
			eps = append(eps, e)
		}
		sort.Ints(eps)
		for _, e := range eps {
			ep := Episode{Episode: e}
			if h, ok := got[[2]int{n, e}]; ok {
				ep.State, ep.Job, ep.Res = h.state, h.job, h.res
			} else if hasPack {
				ep.State, ep.Job = pack.state, pack.job
			} else if list := b.eps[e]; len(list) > 0 {
				ep.State = Missing
				sort.Slice(list, func(i, k int) bool { return list[i].Time > list[k].Time })
				ep.Releases = list[:min(len(list), 5)]
			} else {
				ep.State = None
			}
			switch ep.State {
			case Missing:
				se.Missing++
			case Have, Plex, Queue:
				se.Have++
			}
			se.Episodes = append(se.Episodes, ep)
		}
		se.Total = len(se.Episodes)
		if se.Missing > 0 && len(b.packs) > 0 {
			sort.Slice(b.packs, func(i, k int) bool { return b.packs[i].Time > b.packs[k].Time })
			se.Packs = b.packs[:min(len(b.packs), 3)]
		}
		v.Missing += se.Missing
		v.Have += se.Have
		v.Total += se.Total
		v.Seasons = append(v.Seasons, se)
	}
	return v, nil
}

// jobEpisode: Gehört der Job zur Serie, und welche Folge (Episode 0 = ganze Staffel) ist es?
func jobEpisode(j store.JobRef, sh *store.WatchShow, key string, names map[string]bool) (season, episode int, ok bool) {
	var in xrel.Info
	if len(j.Xrel) > 0 {
		_ = json.Unmarshal(j.Xrel, &in)
	}
	p := tmdb.Parse(j.Name)
	season, episode = in.Season, in.Episode
	if season == 0 {
		season, episode = p.Season, p.Episode
	}
	if season <= 0 {
		return 0, 0, false
	}
	switch {
	case names[strings.ToLower(j.Name)]:
	case in.TitleLink != "" && sh.Link != "" && in.TitleLink == sh.Link:
	case key != "" && (norm(in.Title) == key || norm(p.Title) == key):
	default:
		return 0, 0, false
	}
	return season, episode, true
}

// norm macht Titel vergleichbar: nur Buchstaben und Ziffern, klein.
func norm(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// plexEpisodes fragt Plex nach den Folgen der Serie (zwischengespeichert).
func (w *Service) plexEpisodes(ctx context.Context, sh *store.WatchShow, s config.Settings) plexShow {
	w.mu.Lock()
	ps, ok := w.plexes[sh.ID]
	w.mu.Unlock()
	if ok && time.Since(ps.at) < plexTTL {
		return ps
	}
	qctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	_, eps, found, err := w.px.ShowEpisodes(qctx, s.Plex.URL, s.Plex.Token, plex.Query{IMDb: sh.IMDb, Titles: []string{sh.Title}})
	ps = plexShow{at: time.Now(), found: found, eps: map[[2]int]int{}, err: err != nil}
	if err != nil {
		w.log.Debug("Watchlist: Plex query failed", "show", sh.Title, "err", err)
		ps.at = time.Now().Add(-plexTTL + time.Minute) // in einer Minute erneut versuchen
	}
	for _, e := range eps {
		k := [2]int{e.Season, e.Episode}
		if e.Res > ps.eps[k] || ps.eps[k] == 0 {
			ps.eps[k] = e.Res
		}
	}
	w.mu.Lock()
	w.plexes[sh.ID] = ps
	w.mu.Unlock()
	return ps
}

// Forget vergisst zwischengespeicherte Plex-Daten (nach geänderten Einstellungen oder Löschen).
func (w *Service) Forget(id int64) {
	w.mu.Lock()
	if id == 0 {
		w.plexes = map[int64]plexShow{}
	} else {
		delete(w.plexes, id)
	}
	w.mu.Unlock()
}

// ValidRes: erlaubte Auflösungen im Filter.
func ValidRes(r int) bool { return r == 0 || r == 720 || r == 1080 || r == 2160 }

// ValidLang: erlaubte Sprachen im Filter.
func ValidLang(l string) bool { return l == "" || l == "german" || l == "english" }

// Message baut die Telegram-Nachricht zu neuen Releases (title und lines schon HTML-sicher).
func Message(lang, title string, lines []string, more int) string {
	text := i18n.R("tg.watch_new", "title", title, "lines", strings.Join(lines, "\n")).Text(lang)
	if more > 0 {
		text += "\n" + i18n.R("tg.watch_more", "n", more).Text(lang)
	}
	return text
}
