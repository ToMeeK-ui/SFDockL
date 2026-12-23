// SPDX-License-Identifier: MIT

// SFDockL lädt SFDL-Dateien per FTP, entpackt und sortiert die Downloads.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/api"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/jobs"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/logfile"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/notify"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/redact"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/secret"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/watch"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/watchlist"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/webui"
)

// version wird beim Build gesetzt (-ldflags "-X main.version=…").
var version = "dev"

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func main() {
	health := flag.Bool("health", false, "health check against the running service (for Docker)")
	flag.Parse()
	listen := env("SFDOCKL_LISTEN", ":3001")
	if *health {
		os.Exit(healthcheck(listen))
	}
	if err := run(listen); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

func run(listen string) error {
	cfgDir := env("SFDOCKL_CONFIG", "/config")
	level := new(slog.LevelVar)
	// Container-Ausgabe nach Einstellung, die Datei /config/logs/sfdockl.log immer ausführlich.
	// Zugangsdaten aus SFDL-Dateien werden in beiden geschwärzt.
	var h slog.Handler = slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: level})
	lf, err := logfile.Open(filepath.Join(cfgDir, "logs", "sfdockl.log"), 10<<20, 5)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Log file not usable:", err)
	} else {
		defer lf.Close()
		h = slog.NewMultiHandler(h, slog.NewTextHandler(lf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	}
	log := slog.New(redact.Handler(h, redact.Default))

	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		return err
	}
	box, err := secret.LoadOrCreate(filepath.Join(cfgDir, "secret.key"))
	if err != nil {
		return fmt.Errorf("key: %w", err)
	}
	st, err := store.Open(filepath.Join(cfgDir, "sfdockl.db"), box)
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	defer st.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Erster Start: Pfade und SFDL-Passwörter aus der Umgebung übernehmen, danach nur noch die Oberfläche.
	set, seed, err := config.Seed(ctx, st, os.Getenv)
	if err != nil {
		log.Error("Settings unreadable, using defaults", "err", err)
	}
	if len(seed.Applied) > 0 || seed.Passwords > 0 {
		log.Info("Start values taken from environment", "vars", strings.Join(seed.Applied, ","), "sfdl_passwords", seed.Passwords)
	}
	if seed.Ignored != nil {
		log.Warn("Start values from environment not used", "err", seed.Ignored)
	}
	setLevel(level, set.Maintenance.LogLevel)

	m := jobs.New(st, jobs.NewHub(), set, log)
	m.Version = version
	w := watch.New(m, log)

	var web fs.FS = webui.FS()
	if dir := os.Getenv("SFDOCKL_WEB"); dir != "" { // Entwicklung: Oberfläche direkt vom Datenträger
		web = os.DirFS(dir)
	}
	srv := api.New(st, m, web, version, log)
	if lf != nil {
		srv.LogPath = lf.Path()
	}
	// Geschwindigkeitslimit aus Home Assistant: speichern wie in der Oberfläche.
	setLimit := func(ctx context.Context, kbs int) error {
		s := m.Settings()
		s.Speed.LimitKBs = kbs
		saved, err := config.Save(ctx, st, s, m.Settings())
		if err != nil {
			return err
		}
		m.SetSettings(saved)
		return nil
	}
	nt := notify.New(m, setLimit, version, log)
	srv.MQTTStatus = func() any { return nt.Status() }
	srv.TelegramStatus = func() any { return nt.TelegramStatus() }
	srv.Notify = nt
	wl := watchlist.New(st, m, m.Xrel(), m.Plex(), log)
	wl.Telegram = func(text func(lang string) string) {
		if m.Settings().Telegram.Enabled {
			nt.TelegramText(text)
		}
	}
	wl.MQTT = func(f watchlist.Found) { nt.MQTTEvent(f) }
	wl.Webhook = func(f watchlist.Found) { go nt.WebhookWatchlist(f) }
	srv.Watch = wl
	srv.OnSettings = func(s config.Settings) {
		setLevel(level, s.Maintenance.LogLevel)
		go diagnose(log, s)
		go nt.Apply(s)
		w.Kick()
		wl.Forget(0)
	}
	hs := &http.Server{
		Addr: listen, Handler: srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 120 * time.Second,
		MaxHeaderBytes: 64 << 10,
	}

	hs.RegisterOnShutdown(srv.Stop)

	done := make(chan error, 1)
	go func() { done <- m.Run(ctx) }()
	go w.Run(ctx)
	go nt.Run(ctx)
	go wl.Run(ctx)
	go maintenance(ctx, st, m, log)
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = hs.Shutdown(sctx)
	}()

	log.Info("SFDockL started", "version", version, "listen", listen, "config", cfgDir, "uid", os.Getuid(), "gid", os.Getgid())
	diagnose(log, set)
	if err := hs.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		stop()
		<-done
		return err
	}
	err = <-done
	log.Info("SFDockL stopped")
	if errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}

func setLevel(l *slog.LevelVar, s string) {
	switch s {
	case "debug":
		l.Set(slog.LevelDebug)
	case "warn":
		l.Set(slog.LevelWarn)
	default:
		l.Set(slog.LevelInfo)
	}
}

// maintenance räumt stündlich alte Sitzungen, den Verlauf und den Arbeitsordner auf.
func maintenance(ctx context.Context, st *store.Store, m *jobs.Manager, log *slog.Logger) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		_ = st.PruneSessions(ctx)
		m.WorkCheck(ctx)
		if days := m.Settings().Maintenance.HistoryDays; days > 0 {
			if n, err := st.PruneHistory(ctx, time.Now().AddDate(0, 0, -days)); err == nil && n > 0 {
				log.Info("Old history removed", "count", n)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func healthcheck(listen string) int {
	host := listen
	if len(host) > 0 && host[0] == ':' {
		host = "127.0.0.1" + host
	}
	c := http.Client{Timeout: 5 * time.Second}
	res, err := c.Get("http://" + host + "/api/v1/health")
	if err != nil {
		return 1
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}
