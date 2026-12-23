// SPDX-License-Identifier: MIT

// Package config enthält alle Einstellungen, die in der Oberfläche änderbar sind,
// mit Standardwerten und Prüfung. Gespeichert werden sie als JSON in der Datenbank.
package config

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/i18n"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/naming"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
)

// Mask steht in der API statt eines gespeicherten Geheimnisses. Kommt es unverändert zurück, bleibt der alte Wert.
const Mask = "••••••••"

// Settings sind alle Einstellungen.
type Settings struct {
	General     General     `json:"general"`
	Paths       Paths       `json:"paths"`
	Downloads   Downloads   `json:"downloads"`
	Verify      Verify      `json:"verify"`
	Connection  Connection  `json:"connection"`
	Speed       Speed       `json:"speed"`
	Extract     Extract     `json:"extract"`
	Cleanup     Cleanup     `json:"cleanup"`
	Security    Security    `json:"security"`
	Maintenance Maintenance `json:"maintenance"`
	Speedreport Speedreport `json:"speedreport"`
	Sort        Sort        `json:"sort"`
	Notify      Notify      `json:"notify"`
	Create      Create      `json:"create"`
	Telegram    Telegram    `json:"telegram"`
	Plex        Plex        `json:"plex"`
	Watchlist   Watchlist   `json:"watchlist"`
}

// Watchlist: Serien bei xREL beobachten und zeigen, welche Folgen noch fehlen. Geladen wird
// nichts von selbst, die Liste ist nur eine Übersicht (und auf Wunsch eine Telegram-Nachricht).
type Watchlist struct {
	Enabled  bool `json:"enabled"`
	Hours    int  `json:"hours"`    // so oft wird xREL nach neuen Releases gefragt
	P2P      bool `json:"p2p"`      // auch P2P-Releases von xREL zählen
	Telegram bool `json:"telegram"` // Nachricht, wenn eine fehlende Folge neu bei xREL auftaucht
	MQTT     bool `json:"mqtt"`     // dasselbe als Ereignis watchlist auf <topic>/event
	Webhook  bool `json:"webhook"`  // dasselbe als POST an notify.webhook (Standard aus, alte Empfänger kennen es nicht)
}

// Plex: Abgleich mit der eigenen Plex-Bibliothek. Nur ein Hinweis in der Warteschlange
// („schon in Plex (720p)“), es wird nichts angehalten.
type Plex struct {
	Enabled bool   `json:"enabled"`
	URL     string `json:"url"`   // z. B. http://192.168.1.10:32400
	Token   string `json:"token"` // X-Plex-Token (geheim)
}

// Telegram: eigener Bot (über BotFather angelegt). Bei „Zu prüfen“ kommt eine Nachricht mit
// Kategorie-Knöpfen, ein Tipp sortiert ein. Nur freigegebene Chats dürfen etwas auslösen.
type Telegram struct {
	Enabled bool   `json:"enabled"`
	Token   string `json:"token"`  // geheim
	Chats   string `json:"chats"`  // Chat-IDs, getrennt durch Leerzeichen, Komma oder Zeilen
	Review  bool   `json:"review"` // Nachricht bei „Zu prüfen“ (mit Knöpfen)
	Done    bool   `json:"done"`   // Nachricht bei fertig
	Failed  bool   `json:"failed"` // Nachricht bei Fehler
	Proxy   bool   `json:"proxy"`  // über den SOCKS5-Proxy aus connection.proxy
}

var reTelegramToken = regexp.MustCompile(`^[0-9]{5,15}:[A-Za-z0-9_-]{30,64}$`)

// ChatIDs liefert die freigegebenen Chat-IDs (ungültige Einträge fallen weg).
func (t Telegram) ChatIDs() []int64 {
	var out []int64
	for _, f := range strings.FieldsFunc(t.Chats, func(r rune) bool { return r == ',' || r == ';' || unicode.IsSpace(r) }) {
		if id, err := strconv.ParseInt(f, 10, 64); err == nil && id != 0 {
			out = append(out, id)
		}
	}
	return out
}

// Create: Standardwerte für „SFDL erstellen“.
type Create struct {
	Uploader   string `json:"uploader"`
	Encrypt    bool   `json:"encrypt"`     // neue SFDL verschlüsseln
	Password   string `json:"password"`    // geheim; leer = öffentliches Standardpasswort des Formats
	MaxThreads int    `json:"max_threads"` // MaxDownloadThreads in der SFDL
	Exclude    string `json:"exclude"`     // je Zeile ein Muster (*.nfo, Sample …), gilt beim Aufnehmen von Dateien
}

type General struct {
	Language string `json:"language"` // auto (wie der Browser), de, en
	Theme    string `json:"theme"`    // auto, dark, light
	Units    string `json:"units"`    // decimal (MB = 1000²) oder binary (MiB = 1024²)
	// Browser-Benachrichtigung bei fertig, Fehler und „Zu prüfen“ (wenn der Tab im Hintergrund ist)
	Notify      bool `json:"notify"`
	NotifySound bool `json:"notify_sound"` // kurzer Ton dazu
}

type Paths struct {
	Watch         string `json:"watch"`           // überwachter Eingangsordner
	WatchEnabled  bool   `json:"watch_enabled"`   // Ordner überwachen
	WatchInterval int    `json:"watch_interval"`  // Sekunden zwischen zwei Durchläufen
	WatchDone     string `json:"watch_done"`      // was mit eingelesenen SFDL passiert: delete, move
	WatchDirs     string `json:"watch_dirs"`      // Namen der Unterordner: de = erledigt/fehler, en = done/failed
	Work          string `json:"work"`            // Arbeitsordner für unfertige Downloads
	Target        string `json:"target"`          // Standard-Ziel für fertige Downloads
	SFDLCopy      bool   `json:"sfdl_copy"`       // Kopie der SFDL zu den fertigen Dateien legen
	WorkCleanDays int    `json:"work_clean_days"` // Verwaiste Ordner im Arbeitsordner nach so vielen Tagen löschen, 0 = nie
}

type Downloads struct {
	MaxJobs        int    `json:"max_jobs"`            // gleichzeitige Jobs
	MaxConnTotal   int    `json:"max_conn_total"`      // Verbindungen gesamt
	MaxConnPerJob  int    `json:"max_conn_per_job"`    // Verbindungen je Job
	MaxConnPerSrv  int    `json:"max_conn_per_server"` // Verbindungen je Server über alle Jobs, 0 = unbegrenzt
	RespectSFDL    bool   `json:"respect_sfdl"`        // MaxDownloadThreads/ForceSingleConnection der SFDL beachten
	Skip           string `json:"skip"`                // „Nicht laden“: Muster je Zeile (Dateiname oder Ordner), dazu die Blocklist
	Existing       string `json:"existing"`            // vorhandene Dateien: resume, overwrite, skip
	DuplicateSFDL  string `json:"duplicate_sfdl"`      // gleiche SFDL nochmal: skip, allow
	AlreadyLoaded  string `json:"already_loaded"`      // gleicher Name schon fertig: warn, skip, allow
	StartPaused    bool   `json:"start_paused"`        // neue Jobs angehalten anlegen
	PickFiles      bool   `json:"pick_files"`          // erst nur die Dateiliste holen, dann anhalten (Dateien wählen)
	Preview        bool   `json:"preview"`             // Videos im Browser ansehen, dafür Samples zuerst laden
	DeleteOnCancel bool   `json:"delete_on_cancel"`    // Teildateien beim Abbrechen löschen
	SpaceCheck     bool   `json:"space_check"`         // vor dem Laden freien Platz prüfen
	MinFreeMB      int    `json:"min_free_mb"`         // so viel muss danach noch frei bleiben
}

type Connection struct {
	TimeoutSec       int    `json:"timeout_sec"`         // Verbindungsaufbau und Befehle
	StallSec         int    `json:"stall_sec"`           // so lange ohne Daten = hängt
	RetryMax         int    `json:"retry_max"`           // Versuche je Job (0 = unbegrenzt bei „Server voll“)
	RetryPauseSec    int    `json:"retry_pause_sec"`     // erste Pause
	RetryPauseMaxSec int    `json:"retry_pause_max_sec"` // längste Pause
	ServerFullSec    int    `json:"server_full_sec"`     // Pause, wenn der Server voll ist
	AutoRetry        bool   `json:"auto_retry"`          // fehlgeschlagene Jobs später neu starten (nur vorübergehende Fehler)
	AutoRetryMin     int    `json:"auto_retry_min"`      // nach so vielen Minuten
	AutoRetryMax     int    `json:"auto_retry_max"`      // so oft je Job
	DisableEPSV      bool   `json:"disable_epsv"`
	TLSVerify        bool   `json:"tls_verify"`
	Proxy            string `json:"proxy"` // socks5://user:pass@host:port (geheim)
}

type Speed struct {
	LimitKBs int `json:"limit_kbs"` // 0 = unbegrenzt
}

// Verify prüft geladene Dateien gegen Prüfsummen aus srrDB, der SFDL oder aus SFV-Dateien.
type Verify struct {
	Enabled      bool `json:"enabled"`
	Retries      int  `json:"retries"`       // so oft werden fehlerhafte Dateien neu geladen
	SrrDB        bool `json:"srrdb"`         // Größe und CRC wie beim Scene-Original (srrDB), auch ohne Entpacken
	SrrDBRestore bool `json:"srrdb_restore"` // fehlende NFO/SFV des Originals von srrDB holen
}

type Extract struct {
	Enabled        bool   `json:"enabled"`
	DeleteArchives bool   `json:"delete_archives"`
	Nested         bool   `json:"nested"`    // Archive in Archiven entpacken
	Passwords      string `json:"passwords"` // ein Passwort je Zeile (geheim)
}

type Cleanup struct {
	DeleteSFV     bool   `json:"delete_sfv"`
	DeleteNFO     bool   `json:"delete_nfo"`
	DeleteURL     bool   `json:"delete_url"`
	DeleteSamples bool   `json:"delete_samples"`
	RemoveEmpty   bool   `json:"remove_empty"`
	Blocklist     string `json:"blocklist"` // Muster je Zeile, z. B. *.exe
	FileMode      string `json:"file_mode"` // z. B. 0664
	DirMode       string `json:"dir_mode"`  // z. B. 0775
}

type Security struct {
	SessionDays      int  `json:"session_days"`
	LoginPerMinute   int  `json:"login_per_minute"`
	SecureCookie     bool `json:"secure_cookie"` // nur über HTTPS (hinter Reverse Proxy)
	MaxUploadKB      int  `json:"max_upload_kb"`
	TrustProxyHeader bool `json:"trust_proxy_header"` // X-Forwarded-For für Rate-Limit nutzen
}

type Maintenance struct {
	HistoryDays int    `json:"history_days"` // 0 = für immer
	LogLevel    string `json:"log_level"`    // debug, info, warn
}

// Speedreport: Bericht nach jedem fertigen Download (BBCode zum Kopieren).
type Speedreport struct {
	Enabled    bool   `json:"enabled"`
	WriteFile  bool   `json:"write_file"` // speedreport.txt zu den geladenen Dateien
	User       string `json:"user"`
	Connection string `json:"connection"` // z. B. „1000/50 Glasfaser“
	Comment    string `json:"comment"`
	Thanks     string `json:"thanks"`   // Dankessatz, {uploader} wird ersetzt
	Format     string `json:"format"`   // bbcode (Foren) oder text
	Language   string `json:"language"` // de oder en: Standardvorlage, Standard-Dank, Zahlen, Datum
	Template   string `json:"template"` // leer = Standardvorlage
}

// Notify: Status und Ereignisse an Home Assistant (MQTT mit Discovery) und an einen Webhook.
type Notify struct {
	MQTT            bool   `json:"mqtt"`
	MQTTHost        string `json:"mqtt_host"` // Rechnername oder IP des Brokers, z. B. mosquitto
	MQTTPort        int    `json:"mqtt_port"`
	MQTTTLS         bool   `json:"mqtt_tls"`
	MQTTUser        string `json:"mqtt_user"`
	MQTTPassword    string `json:"mqtt_password"`    // geheim
	MQTTTopic       string `json:"mqtt_topic"`       // Basis-Topic, z. B. sfdockl
	Discovery       bool   `json:"discovery"`        // Home Assistant legt das Gerät von selbst an
	DiscoveryPrefix string `json:"discovery_prefix"` // Standard homeassistant
	Webhook         string `json:"webhook"`          // URL für POST bei fertig, Fehler, „Zu prüfen“ (geheim, leer = aus)
	MQTTProxy       bool   `json:"mqtt_proxy"`       // über den SOCKS5-Proxy aus connection.proxy
}

// Sort: Kategorien erkennen und fertige Downloads in passende Ordner einsortieren.
type Sort struct {
	Enabled       bool       `json:"enabled"`
	MediaDir      string     `json:"media_dir"`      // relative Kategorie-Ziele liegen hier drunter
	Review        string     `json:"review"`         // „Zu prüfen“: unsure (keine Regel passt), always, never
	TMDBKey       string     `json:"tmdb_key"`       // TMDB-API-Key (geheim); leer = TMDB aus
	Xrel          bool       `json:"xrel"`           // Release-Infos bei xREL nachschlagen
	XrelAlternate bool       `json:"xrel_alternate"` // Ausweich-Adresse api-alternate.xrel.top
	Categories    []Category `json:"categories"`     // Reihenfolge = Priorität
}

// Category ist eine Regel. Gefüllte Felder gelten mit UND, die Zeilen eines Feldes mit ODER.
// Je Zeile ein Wort oder /Regex/. Eine Kategorie ohne Bedingungen wird nur von Hand gewählt.
type Category struct {
	Name     string `json:"name"`
	Target   string `json:"target"`   // relativ zum Medienordner oder absolut, leer = paths.target
	Any      string `json:"any"`      // Name enthält eins von
	Also     string `json:"also"`     // und eins von
	Not      string `json:"not"`      // aber nicht
	Uploader string `json:"uploader"` // Uploader ist einer von
	Ext      string `json:"ext"`      // überwiegende Endung ist eine von
	Xrel     string `json:"xrel"`     // xREL-Typ (movie, tv …): hilft, wenn keine Regel passt
	Learned  string `json:"learned"`  // gelernte Uploader (je Zeile einer): passt allein, vor allen Regeln
	// Aktionen für Downloads dieser Kategorie
	Priority    string `json:"priority"`     // "" (normal), high, low: Platz in der Warteschlange
	NoExtract   bool   `json:"no_extract"`   // Archive nicht entpacken
	StartPaused bool   `json:"start_paused"` // angehalten anlegen (wenn die Kategorie schon beim Hinzufügen passt)
	NFO         bool   `json:"nfo"`          // NFO-Datei mit Poster und Fanart von TMDB (Kodi/Jellyfin), braucht den TMDB-Key
	// Benennung beim Einsortieren nach dem gewählten TMDB-Titel, Platzhalter siehe Paket naming. Leer = Release-Name bleibt.
	RenameDir  string `json:"rename_dir"`  // Ordner unter dem Ziel, mit / für Unterordner („{title} ({year})/Season {season}“)
	RenameFile string `json:"rename_file"` // Name der Videodatei ohne Endung („{title} - S{season}E{episode}“)
}

// Named: die Kategorie benennt Ordner oder Dateien beim Einsortieren um.
func (c Category) Named() bool { return c.RenameDir != "" || c.RenameFile != "" }

// UnmarshalJSON fängt bei null an: fehlende Felder bleiben leer, statt Werte einer
// Standard-Kategorie an derselben Stelle zu erben (json füllt vorhandene Listen-Elemente).
func (c *Category) UnmarshalJSON(b []byte) error {
	type plain Category
	var p plain
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	*c = Category(p)
	return nil
}

// DefaultCategories sind die Vorlagen beim ersten Start, alle in der Oberfläche änderbar.
func DefaultCategories() []Category {
	l := func(v ...string) string { return strings.Join(v, "\n") }
	episode := `/\bS\d{1,2}(E\d{1,3})?\b/`
	return []Category{
		{Name: "Doku", Target: "Doku", Any: l("Doku", "Dokumentation", "Docu", "Documentary")},
		{Name: "Anime Serien", Target: "Anime Serien", Any: "Anime", Also: l(episode, "Complete")},
		{Name: "Anime Movies", Target: "Anime Movies", Any: "Anime"},
		{Name: "Serien", Target: "Serien", Any: l(episode, `/\bSeason\W?\d+/`, `/\bStaffel\W?\d+/`), Xrel: "tv"},
		{Name: "Hörbuch", Any: l("Hörbuch", "Hoerbuch", "Hörspiel", "Hoerspiel", "Audiobook")},
		{Name: "Musik", Ext: l("mp3", "flac", "m4a", "ogg", "wav", "aac")},
		{Name: "Movies", Target: "Movies", Ext: l("mkv", "mp4", "avi", "m2ts", "ts", "wmv", "mov"), Xrel: "movie"},
		{Name: "Sonstiges"},
	}
}

// DefaultBlocklist: eigene Muster plus die Liste schädlicher Dateien aus SFDL.NET (n0ix, MIT:
// *.scr, *.lnk, IMG001.exe, info.zip). Groß-/Kleinschreibung spielt keine Rolle.
const DefaultBlocklist = "*.exe\n*.scr\n*.bat\n*.cmd\n*.lnk\n*.vbs\nimg001.exe\ninfo.zip"

// oldBlocklist war der Standard bis 0.1.5. Wer ihn nie geändert hat, bekommt beim Laden den neuen.
const oldBlocklist = "*.exe\n*.scr\n*.bat\n*.cmd\n*.lnk\n*.vbs"

// Defaults sind die Werte beim ersten Start. Pfade passen zum Container.
func Defaults() Settings {
	return Settings{
		General: General{Language: "auto", Theme: "auto", Units: "decimal", Notify: true},
		Paths:   Paths{Watch: "/sfdl", WatchEnabled: true, WatchInterval: 10, WatchDone: "move", WatchDirs: i18n.DE, Work: "/downloads/.sfdockl", Target: "/downloads", WorkCleanDays: 7},
		Downloads: Downloads{MaxJobs: 2, MaxConnTotal: 6, MaxConnPerJob: 3, RespectSFDL: true,
			Existing: "resume", DuplicateSFDL: "skip", AlreadyLoaded: "warn", Preview: true, SpaceCheck: true, MinFreeMB: 1024},
		Verify: Verify{Enabled: true, Retries: 2, SrrDB: true, SrrDBRestore: true},
		Connection: Connection{TimeoutSec: 20, StallSec: 60, RetryMax: 10, RetryPauseSec: 30, RetryPauseMaxSec: 900, ServerFullSec: 120,
			AutoRetry: true, AutoRetryMin: 30, AutoRetryMax: 3},
		Extract:     Extract{Enabled: true, DeleteArchives: true, Nested: true},
		Cleanup:     Cleanup{RemoveEmpty: true, Blocklist: DefaultBlocklist, FileMode: "0664", DirMode: "0775"},
		Security:    Security{SessionDays: 30, LoginPerMinute: 10, MaxUploadKB: 4096},
		Maintenance: Maintenance{HistoryDays: 365, LogLevel: "info"},
		Speedreport: Speedreport{Enabled: true, WriteFile: true, Format: "bbcode", Language: i18n.DE, Thanks: i18n.T(i18n.DE, "sr.thanks", nil)},
		Sort:        Sort{Enabled: true, MediaDir: "/media", Review: "unsure", Xrel: true, Categories: DefaultCategories()},
		Notify:      Notify{MQTTPort: 1883, MQTTTopic: "sfdockl", Discovery: true, DiscoveryPrefix: "homeassistant"},
		Create:      Create{Encrypt: true, MaxThreads: 3},
		Telegram:    Telegram{Review: true},
		Watchlist:   Watchlist{Enabled: true, Hours: 6, P2P: true, Telegram: true, MQTT: true},
	}
}

// FieldError ist ein Prüffehler zu einem Feld (Pfad wie „downloads.max_jobs“).
type FieldError struct {
	Field string   `json:"field"`
	Msg   string   `json:"msg"` // deutscher Text
	Ref   i18n.Ref `json:"ref"`
}

// ValidationError sammelt alle Prüffehler.
type ValidationError []FieldError

func (v ValidationError) Error() string {
	var b []string
	for _, f := range v {
		b = append(b, f.Field+": "+f.Ref.Text(i18n.EN))
	}
	return "invalid settings: " + strings.Join(b, "; ")
}

// Validate prüft alle Werte.
func (s *Settings) Validate() error {
	var errs ValidationError
	add := func(f, key string, kv ...any) {
		r := i18n.R(key, kv...)
		errs = append(errs, FieldError{f, r.Text(i18n.DE), r})
	}
	rng := func(f string, v, lo, hi int) {
		if v < lo || v > hi {
			add(f, "val.range", "min", lo, "max", hi)
		}
	}
	oneOf := func(f, v string, allowed ...string) {
		for _, a := range allowed {
			if v == a {
				return
			}
		}
		add(f, "val.one_of", "allowed", strings.Join(allowed, ", "))
	}
	oneOf("general.language", s.General.Language, "auto", "de", "en")
	oneOf("general.units", s.General.Units, "decimal", "binary")
	oneOf("general.theme", s.General.Theme, "auto", "dark", "light")
	for f, p := range map[string]string{"paths.watch": s.Paths.Watch, "paths.work": s.Paths.Work, "paths.target": s.Paths.Target} {
		if !isAbs(p) {
			add(f, "val.abs_path")
		}
	}
	rng("paths.watch_interval", s.Paths.WatchInterval, 2, 3600)
	rng("paths.work_clean_days", s.Paths.WorkCleanDays, 0, 3650)
	oneOf("paths.watch_done", s.Paths.WatchDone, "delete", "move")
	oneOf("paths.watch_dirs", s.Paths.WatchDirs, i18n.DE, i18n.EN)
	d := s.Downloads
	rng("downloads.max_jobs", d.MaxJobs, 1, 20)
	rng("downloads.max_conn_total", d.MaxConnTotal, 1, 64)
	rng("downloads.max_conn_per_job", d.MaxConnPerJob, 1, 32)
	rng("downloads.max_conn_per_server", d.MaxConnPerSrv, 0, 64)
	oneOf("downloads.existing", d.Existing, "resume", "overwrite", "skip")
	oneOf("downloads.duplicate_sfdl", d.DuplicateSFDL, "skip", "allow")
	oneOf("downloads.already_loaded", d.AlreadyLoaded, "warn", "skip", "allow")
	rng("downloads.min_free_mb", d.MinFreeMB, 0, 1<<20)
	if len(d.Skip) > 2000 {
		add("downloads.skip", "val.max_len", "max", 2000)
	}
	rng("verify.retries", s.Verify.Retries, 0, 5)
	rng("watchlist.hours", s.Watchlist.Hours, 1, 168)
	c := s.Connection
	rng("connection.timeout_sec", c.TimeoutSec, 3, 300)
	rng("connection.stall_sec", c.StallSec, 5, 900)
	rng("connection.retry_max", c.RetryMax, 0, 1000)
	rng("connection.retry_pause_sec", c.RetryPauseSec, 1, 3600)
	rng("connection.retry_pause_max_sec", c.RetryPauseMaxSec, c.RetryPauseSec, 86400)
	rng("connection.server_full_sec", c.ServerFullSec, 5, 3600)
	rng("connection.auto_retry_min", c.AutoRetryMin, 1, 1440)
	rng("connection.auto_retry_max", c.AutoRetryMax, 1, 100)
	if c.Proxy != "" && c.Proxy != Mask {
		u, err := url.Parse(c.Proxy)
		if err != nil || (u.Scheme != "socks5" && u.Scheme != "socks5h") || u.Host == "" {
			add("connection.proxy", "val.proxy")
		}
	}
	rng("speed.limit_kbs", s.Speed.LimitKBs, 0, 10_000_000)
	for f, m := range map[string]string{"cleanup.file_mode": s.Cleanup.FileMode, "cleanup.dir_mode": s.Cleanup.DirMode} {
		if !validMode(m) {
			add(f, "val.mode")
		}
	}
	rng("security.session_days", s.Security.SessionDays, 1, 365)
	rng("security.login_per_minute", s.Security.LoginPerMinute, 1, 100)
	rng("security.max_upload_kb", s.Security.MaxUploadKB, 64, 65536)
	rng("maintenance.history_days", s.Maintenance.HistoryDays, 0, 36500)
	oneOf("maintenance.log_level", s.Maintenance.LogLevel, "debug", "info", "warn")
	for f, v := range map[string]string{"speedreport.user": s.Speedreport.User, "speedreport.connection": s.Speedreport.Connection} {
		if len(v) > 100 {
			add(f, "val.max_len", "max", 100)
		}
	}
	oneOf("speedreport.format", s.Speedreport.Format, "bbcode", "text")
	oneOf("speedreport.language", s.Speedreport.Language, i18n.DE, i18n.EN)
	if len(s.Speedreport.Thanks) > 300 {
		add("speedreport.thanks", "val.max_len", "max", 300)
	}
	if len(s.Speedreport.Comment) > 1000 {
		add("speedreport.comment", "val.max_len", "max", 1000)
	}
	if len(s.Speedreport.Template) > 4000 {
		add("speedreport.template", "val.max_len", "max", 4000)
	}
	s.validateSort(add)
	s.validateNotify(add, rng)
	rng("create.max_threads", s.Create.MaxThreads, 1, 50)
	if len(s.Create.Uploader) > 200 {
		add("create.uploader", "val.max_len", "max", 200)
	}
	if len(s.Create.Password) > 200 {
		add("create.password", "val.max_len", "max", 200)
	}
	if len(s.Create.Exclude) > 2000 {
		add("create.exclude", "val.max_len", "max", 2000)
	}
	px := s.Plex
	if px.Enabled && strings.TrimSpace(px.URL) == "" {
		add("plex.url", "val.required")
	}
	if u := strings.TrimSpace(px.URL); u != "" {
		pu, err := url.Parse(u)
		if err != nil || (pu.Scheme != "http" && pu.Scheme != "https") || pu.Host == "" || pu.User != nil || pu.RawQuery != "" || len(u) > 500 {
			add("plex.url", "val.url")
		}
	}
	if px.Enabled && strings.TrimSpace(px.Token) == "" {
		add("plex.token", "val.required")
	}
	if len(px.Token) > 200 {
		add("plex.token", "val.max_len", "max", 200)
	}
	tg := s.Telegram
	switch tok := strings.TrimSpace(tg.Token); {
	case tg.Enabled && tok == "":
		add("telegram.token", "val.required")
	case tok != "" && tok != Mask && !reTelegramToken.MatchString(tok):
		add("telegram.token", "val.tg_token")
	}
	for _, f := range strings.FieldsFunc(tg.Chats, func(r rune) bool { return r == ',' || r == ';' || unicode.IsSpace(r) }) {
		if _, err := strconv.ParseInt(f, 10, 64); err != nil {
			add("telegram.chats", "val.tg_chats")
			break
		}
	}
	if len(tg.Chats) > 1000 {
		add("telegram.chats", "val.max_len", "max", 1000)
	}
	if tg.Proxy && s.Connection.Proxy == "" {
		add("telegram.proxy", "val.proxy_missing")
	}
	if s.Notify.MQTTProxy && s.Connection.Proxy == "" {
		add("notify.mqtt_proxy", "val.proxy_missing")
	}
	if len(errs) > 0 {
		return errs
	}
	return nil
}

// validateNotify prüft Broker, Topics und Webhook.
func (s *Settings) validateNotify(add func(f, key string, kv ...any), rng func(f string, v, lo, hi int)) {
	n := s.Notify
	host := strings.TrimSpace(n.MQTTHost)
	switch {
	case n.MQTT && host == "":
		add("notify.mqtt_host", "val.required")
	case len(host) > 253 || strings.ContainsAny(host, "/: \t"):
		add("notify.mqtt_host", "val.host")
	}
	rng("notify.mqtt_port", n.MQTTPort, 1, 65535)
	if len(n.MQTTUser) > 200 {
		add("notify.mqtt_user", "val.max_len", "max", 200)
	}
	if len(n.MQTTPassword) > 200 {
		add("notify.mqtt_password", "val.max_len", "max", 200)
	}
	for f, t := range map[string]string{"notify.mqtt_topic": n.MQTTTopic, "notify.discovery_prefix": n.DiscoveryPrefix} {
		if t == "" || len(t) > 100 || strings.ContainsAny(t, "+#\x00 ") || strings.HasPrefix(t, "/") || strings.HasSuffix(t, "/") {
			add(f, "val.topic")
		}
	}
	if w := n.Webhook; w != "" && w != Mask {
		u, err := url.Parse(w)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(w) > 2000 {
			add("notify.webhook", "val.url")
		}
	}
}

// validateSort prüft Medienordner, „Zu prüfen“ und die Kategorien.
// Fehler an Kategorien heißen sort.categories.<Nr. ab 0>.<feld>.
func (s *Settings) validateSort(add func(f, key string, kv ...any)) {
	so := s.Sort
	if so.MediaDir != "" && !isAbs(so.MediaDir) {
		add("sort.media_dir", "val.abs_path")
	}
	if !slices.Contains([]string{"unsure", "always", "never"}, so.Review) {
		add("sort.review", "val.one_of", "allowed", "unsure, always, never")
	}
	if len(so.TMDBKey) > 200 {
		add("sort.tmdb_key", "val.max_len", "max", 200)
	}
	if len(so.Categories) > 50 {
		add("sort.categories", "val.max_items", "max", 50)
	}
	seen := map[string]bool{}
	for i, c := range so.Categories {
		f := fmt.Sprintf("sort.categories.%d.", i)
		name := strings.TrimSpace(c.Name)
		switch {
		case name == "":
			add(f+"name", "val.required")
		case len(name) > 60:
			add(f+"name", "val.max_len", "max", 60)
		case seen[strings.ToLower(name)]:
			add(f+"name", "val.duplicate")
		}
		seen[strings.ToLower(name)] = true
		if t := c.Target; t != "" && !isAbs(t) {
			for _, part := range strings.FieldsFunc(t, func(r rune) bool { return r == '/' || r == '\\' }) {
				if part == ".." {
					add(f+"target", "val.no_dotdot")
					break
				}
			}
		}
		if !slices.Contains([]string{"", "normal", "high", "low"}, c.Priority) {
			add(f+"priority", "val.one_of", "allowed", "normal, high, low")
		}
		for k, tpl := range map[string]string{"rename_dir": c.RenameDir, "rename_file": c.RenameFile} {
			switch code, name := naming.Check(tpl, k == "rename_file"); code {
			case naming.CodePlaceholder:
				add(f+k, "val.placeholder", "name", name)
			case naming.CodeDotDot:
				add(f+k, "val.no_dotdot")
			case naming.CodeAbs:
				add(f+k, "val.rel_path")
			case naming.CodeSlash:
				add(f+k, "val.no_slash")
			case naming.CodeLen:
				add(f+k, "val.max_len", "max", naming.MaxLen)
			}
		}
		for k, v := range map[string]string{"any": c.Any, "also": c.Also, "not": c.Not, "uploader": c.Uploader, "ext": c.Ext, "xrel": c.Xrel, "learned": c.Learned} {
			if len(v) > 4000 {
				add(f+k, "val.max_len", "max", 4000)
			} else if n := BadPattern(v); n > 0 {
				add(f+k, "val.regex", "line", n)
			}
		}
	}
}

// Learn trägt einen Uploader als gelernt bei einer Kategorie ein und nimmt ihn bei allen
// anderen heraus. Rückgabe: geändert, Name der Kategorie (false, "" = Kategorie unbekannt).
func (so *Sort) Learn(category, uploader string) (changed bool, name string) {
	uploader = strings.TrimSpace(uploader)
	idx := -1
	for i, c := range so.Categories {
		if strings.EqualFold(strings.TrimSpace(c.Name), strings.TrimSpace(category)) {
			idx = i
		}
	}
	if idx < 0 || uploader == "" {
		return false, ""
	}
	for i := range so.Categories {
		var keep []string
		has := false
		for _, l := range strings.Split(so.Categories[i].Learned, "\n") {
			l = strings.TrimSpace(l)
			switch {
			case l == "":
			case strings.EqualFold(l, uploader):
				has = true
				if i == idx {
					keep = append(keep, l)
				} else {
					changed = true
				}
			default:
				keep = append(keep, l)
			}
		}
		if i == idx && !has {
			keep = append(keep, uploader)
			changed = true
		}
		so.Categories[i].Learned = strings.Join(keep, "\n")
	}
	return changed, so.Categories[idx].Name
}

// BadPattern prüft alle /Regex/-Zeilen eines Feldes. Rückgabe: erste fehlerhafte Zeile (ab 1), 0 = alles gut.
func BadPattern(field string) int {
	for i, l := range strings.Split(field, "\n") {
		l = strings.TrimSpace(l)
		if len(l) >= 3 && l[0] == '/' && l[len(l)-1] == '/' {
			if _, err := regexp.Compile("(?i)" + l[1:len(l)-1]); err != nil {
				return i + 1
			}
		}
	}
	return 0
}

func isAbs(p string) bool { return strings.HasPrefix(p, "/") || (len(p) > 2 && p[1] == ':') }

func validMode(m string) bool {
	if m == "" {
		return true // nicht ändern
	}
	if len(m) < 3 || len(m) > 4 {
		return false
	}
	for _, r := range m {
		if r < '0' || r > '7' {
			return false
		}
	}
	return true
}

// secrets liefert Zeiger auf alle geheimen Felder.
func (s *Settings) secrets() []*string {
	return []*string{&s.Connection.Proxy, &s.Extract.Passwords, &s.Sort.TMDBKey, &s.Notify.MQTTPassword, &s.Notify.Webhook, &s.Create.Password, &s.Telegram.Token, &s.Plex.Token}
}

// Masked gibt eine Kopie ohne Geheimnisse zurück (für die API).
func (s Settings) Masked() Settings {
	for _, p := range s.secrets() {
		if *p != "" {
			*p = Mask
		}
	}
	return s
}

// WithoutSecrets gibt eine Kopie mit leeren Geheimnissen zurück (für den Export).
func (s Settings) WithoutSecrets() Settings {
	for _, p := range s.secrets() {
		*p = ""
	}
	return s
}

// MaskEmptySecrets setzt leere Geheimnisse auf Mask, damit Save die alten Werte behält (Import).
func (s *Settings) MaskEmptySecrets() {
	for _, p := range s.secrets() {
		if *p == "" {
			*p = Mask
		}
	}
}

// Unmask ersetzt unveränderte Masken durch die Werte aus old. Hat sich die Adresse geändert, zu der ein
// Geheimnis gehört (Plex-URL, MQTT-Host), bleibt es leer: sonst ginge es ungefragt an einen anderen Server.
func (s *Settings) Unmask(old Settings) {
	if s.Plex.Token == Mask && !sameAddr(s.Plex.URL, old.Plex.URL) {
		s.Plex.Token = ""
	}
	if s.Notify.MQTTPassword == Mask && !sameAddr(s.Notify.MQTTHost, old.Notify.MQTTHost) {
		s.Notify.MQTTPassword = ""
	}
	ns, olds := s.secrets(), old.secrets()
	for i := range ns {
		if *ns[i] == Mask {
			*ns[i] = *olds[i]
		}
	}
}

// sameAddr: gleiche Adresse, egal ob Groß-/Kleinschreibung, Leerzeichen oder Schrägstrich am Ende.
func sameAddr(a, b string) bool {
	norm := func(s string) string { return strings.TrimRight(strings.ToLower(strings.TrimSpace(s)), "/") }
	return norm(a) == norm(b)
}

// ExtractPasswords liefert die Entpack-Passwörter als Liste.
func (s *Settings) ExtractPasswords() []string {
	var out []string
	for _, l := range strings.Split(s.Extract.Passwords, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

const key = "settings"

// Load liest die Einstellungen. Fehlende Felder bekommen den Standardwert.
func Load(ctx context.Context, st *store.Store) (Settings, error) {
	s := Defaults()
	raw, err := st.GetSetting(ctx, key)
	if errors.Is(err, store.ErrNotFound) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		return Defaults(), fmt.Errorf("stored settings unreadable: %w", err)
	}
	for _, p := range s.secrets() {
		if *p, err = st.Box().Open(*p); err != nil {
			return s, err
		}
	}
	if s.Cleanup.Blocklist == oldBlocklist {
		s.Cleanup.Blocklist = DefaultBlocklist
	}
	return s, nil
}

// Save prüft und speichert. Unveränderte Masken übernehmen den alten Wert aus old.
func Save(ctx context.Context, st *store.Store, s Settings, old Settings) (Settings, error) {
	s.Unmask(old)
	if err := s.Validate(); err != nil {
		return old, err
	}
	enc := s
	box := st.Box()
	for _, p := range (&enc).secrets() {
		*p = box.Seal(*p)
	}
	data, err := json.Marshal(enc)
	if err != nil {
		return old, err
	}
	if err := st.SetSetting(ctx, key, string(data)); err != nil {
		return old, err
	}
	return s, nil
}
