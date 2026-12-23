// SPDX-License-Identifier: MIT

// Package play bereitet Videos für den Browser auf: Angaben lesen (ffprobe) und, wenn der Browser den
// Ton oder den Container nicht kann, das Bild unverändert und den Ton als AAC in MP4 senden (ffmpeg).
//
// Die Programme bekommen die Datei nur als geöffnete Standardeingabe, nie einen Namen oder Pfad. Bei einem Video in
// RARs bekommen sie die geöffneten Teile und die Stellen darin, an denen das Video liegt.
package play

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/rarmap"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/redact"
)

const (
	maxStreams = 2                // gleichzeitige Umwandlungen
	slotWait   = 5 * time.Second  // beim Springen endet der alte Strom kurz nach dem neuen Aufruf
	idleLimit  = 2 * time.Minute  // so lange darf ein Strom stehen (Pause im Browser, hängende Platte)
	probeLimit = 20 * time.Second // Angaben lesen
	stderrKeep = 4 << 10

	// In einem halb geladenen Film fehlt meist das Sprungverzeichnis am Ende. ffprobe geht dann alles bis zur
	// Stelle durch, bei 1,4 GB etwa fünf Sekunden.
	probeLimitRAR = 2 * time.Minute

	// Nur diese Formate, damit keine Wiedergabeliste in einer .mkv andere Dateien oder Adressen öffnet.
	formats = "matroska,webm,mov,mp4,m4a,3gp,3g2,mj2,avi,mpegts,asf"
)

var (
	// ErrNoTool: ffmpeg oder ffprobe fehlt.
	ErrNoTool = errors.New("ffmpeg not found")
	// ErrBusy: alle Plätze sind belegt.
	ErrBusy = errors.New("too many streams")
	// ErrUnreadable: die Datei ist kein lesbares Video.
	ErrUnreadable = errors.New("video not readable")
)

// Player startet ffprobe und ffmpeg und zählt die laufenden Ströme.
type Player struct {
	ffmpeg, ffprobe string
	env             []string
	idle            time.Duration
	wait            time.Duration
	log             *slog.Logger
	slots, probes   chan struct{}
	running         atomic.Int32

	ctx  context.Context
	stop context.CancelFunc

	mu    sync.Mutex
	cache map[string]Info
}

// New sucht ffmpeg und ffprobe im PATH. Fehlen sie, geht nur die direkte Wiedergabe.
func New(log *slog.Logger) *Player {
	p := &Player{idle: idleLimit, wait: slotWait, log: log, env: []string{"LC_ALL=C"},
		slots: make(chan struct{}, maxStreams), probes: make(chan struct{}, maxStreams), cache: map[string]Info{}}
	moreFiles()
	p.ctx, p.stop = context.WithCancel(context.Background())
	a, err1 := exec.LookPath("ffmpeg")
	b, err2 := exec.LookPath("ffprobe")
	if err1 == nil && err2 == nil {
		p.ffmpeg, p.ffprobe = a, b
	}
	return p
}

// Ready sagt, ob umgewandelt werden kann.
func (p *Player) Ready() bool { return p.ffmpeg != "" && p.ffprobe != "" }

// Close beendet alle laufenden Ströme.
func (p *Player) Close() { p.stop() }

// Info sind die Angaben zu einem Video.
type Info struct {
	Duration float64 `json:"duration"` // Sekunden, 0 = unbekannt
	Mime     string  `json:"mime"`     // Container für die direkte Wiedergabe, "" = kann kein Browser
	Video    *Track  `json:"video"`
	Audio    []Track `json:"audio"`
	start    float64 // Zeitstempel des Anfangs (bei TS selten 0)
}

// Track ist eine Bild- oder Tonspur.
type Track struct {
	Index    int    `json:"index"`
	Codec    string `json:"codec"`
	Codecs   string `json:"codecs"` // Kennung für canPlayType, "" = kann kein Browser
	Width    int    `json:"width,omitempty"`
	Height   int    `json:"height,omitempty"`
	Channels int    `json:"channels,omitempty"`
	Lang     string `json:"lang,omitempty"`
	Title    string `json:"title,omitempty"`
}

// input sind die Angaben vor der Eingabe: nur bekannte Formate, Datei nur über die Standardeingabe oder, aus RARs,
// als Abschnitte der Teile (ffmpeg setzt sie zusammen und kann darin springen).
func input(f io.ReadSeeker, before ...string) []string {
	allow, in := "fd,pipe", []string{"-fd", "0", "-i", "fd:"}
	if r, ok := f.(*rarmap.File); ok {
		var parts []string
		nr, last := -1, (*os.File)(nil)
		for _, c := range r.Chunks() {
			if c.F != last {
				nr, last = nr+1, c.F
			}
			parts = append(parts, fmt.Sprintf("subfile,,start,%d,end,%d,,:%s", c.Off, c.Off+c.N, partPath(c.F, nr)))
		}
		allow, in = "concat,subfile,file", []string{"-i", "concat:" + strings.Join(parts, "|")}
	}
	return append([]string{"-protocol_whitelist", allow, "-format_whitelist", formats}, append(before, in...)...)
}

// tail behält das Ende der Fehlerausgabe.
type tail struct{ b []byte }

func (t *tail) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if n := len(t.b) - stderrKeep; n > 0 {
		t.b = append(t.b[:0], t.b[n:]...)
	}
	return len(p), nil
}

func (p *Player) note(what string, t *tail, err error) {
	if text := strings.TrimSpace(string(t.b)); text != "" || err != nil {
		p.log.Debug("Player: "+what, "error", err, "output", redact.Default.Clean(text))
	}
}

// command baut den Aufruf: eigene, fast leere Umgebung (keine Geheimnisse aus dem Container), Datei als Eingabe.
func (p *Player) command(ctx context.Context, bin string, f io.ReadSeeker, args []string) (*exec.Cmd, *tail) {
	c := exec.CommandContext(ctx, bin, args...)
	t := &tail{}
	c.Env, c.Stderr, c.WaitDelay = p.env, t, 2*time.Second
	switch f := f.(type) {
	case *os.File:
		c.Stdin = f
	case *rarmap.File:
		passParts(c, f)
	}
	return c, t
}

func (p *Player) probe(ctx context.Context, f io.ReadSeeker, args []string, out any) error {
	if !p.Ready() {
		return ErrNoTool
	}
	limit := probeLimit
	if _, ok := f.(*rarmap.File); ok {
		limit = probeLimitRAR
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	defer context.AfterFunc(p.ctx, cancel)()
	select {
	case p.probes <- struct{}{}:
		defer func() { <-p.probes }()
	case <-ctx.Done():
		return ErrBusy
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	c, t := p.command(ctx, p.ffprobe, f, append([]string{"-v", "error", "-print_format", "json"}, args...))
	var buf bytes.Buffer
	c.Stdout = &buf
	err := c.Run()
	p.note("ffprobe", t, err)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnreadable, err)
	}
	if err := json.Unmarshal(buf.Bytes(), out); err != nil {
		return fmt.Errorf("%w: %v", ErrUnreadable, err)
	}
	return nil
}

func num(s string) float64 {
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v != v || v < 0 || v > 1e7 {
		return 0
	}
	return v
}

// Info liest Dauer und Spuren. key kennzeichnet die Datei in diesem Zustand, das Ergebnis wird gemerkt.
func (p *Player) Info(ctx context.Context, f io.ReadSeeker, key string) (Info, error) {
	p.mu.Lock()
	in, ok := p.cache[key]
	p.mu.Unlock()
	if ok {
		return in, nil
	}
	var r struct {
		Format struct {
			Name     string `json:"format_name"`
			Start    string `json:"start_time"`
			Duration string `json:"duration"`
		} `json:"format"`
		Streams []stream `json:"streams"`
	}
	if err := p.probe(ctx, f, input(f, "-show_entries",
		"format=format_name,start_time,duration:stream=index,codec_type,codec_name,profile,level,width,height,channels:stream_tags=language,title:stream_disposition=attached_pic"), &r); err != nil {
		return Info{}, err
	}
	in = Info{Duration: num(r.Format.Duration), start: num(r.Format.Start), Mime: mime(r.Format.Name), Audio: []Track{}}
	for _, s := range r.Streams {
		tr := Track{Index: s.Index, Codec: s.Codec, Codecs: s.codecs(), Width: s.Width, Height: s.Height, Channels: s.Channels, Lang: s.Tags.Lang, Title: s.Tags.Title}
		switch {
		case s.Type == "video" && in.Video == nil && s.Disposition.Cover == 0:
			in.Video = &tr
		case s.Type == "audio":
			in.Audio = append(in.Audio, tr)
		}
	}
	p.mu.Lock()
	if len(p.cache) >= 64 {
		clear(p.cache)
	}
	p.cache[key] = in
	p.mu.Unlock()
	return in, nil
}

// Keyframe liefert das Schlüsselbild, bei dem die Wiedergabe für t beginnt (Sekunden ab Anfang).
// Das Bild wird kopiert und kann nur dort einsetzen.
func (p *Player) Keyframe(ctx context.Context, f io.ReadSeeker, in Info, t float64) (float64, error) {
	if in.Video == nil {
		return 0, ErrUnreadable
	}
	if t <= 0 {
		return 0, nil
	}
	var r struct {
		Packets []struct {
			PTS string `json:"pts_time"`
		} `json:"packets"`
	}
	err := p.probe(ctx, f, input(f, "-select_streams", strconv.Itoa(in.Video.Index), "-show_entries", "packet=pts_time",
		"-read_intervals", secs(t+in.start)+"%+#1"), &r)
	if err != nil {
		return 0, err
	}
	if len(r.Packets) == 0 {
		return t, nil
	}
	return max(0, num(r.Packets[0].PTS)-in.start), nil
}

func secs(t float64) string { return strconv.FormatFloat(t, 'f', 3, 64) }

// acquire wartet kurz auf einen freien Platz.
func (p *Player) acquire(ctx context.Context) error {
	tm := time.NewTimer(p.wait)
	defer tm.Stop()
	select {
	case p.slots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-tm.C:
		return ErrBusy
	}
}

func streamArgs(f io.ReadSeeker, in Info, at float64, audio int) []string {
	var before []string
	if at > 0 {
		// Etwas hinter dem Schlüsselbild ansetzen: Bei Videos mit B-Bildern zieht ffmpeg vor dem Springen
		// 3/23 s ab und würde sonst beim Schlüsselbild davor beginnen.
		// noaccurate_seek: Der Ton beginnt mit dem Bild und nicht erst an der gewünschten Stelle.
		before = []string{"-ss", secs(at + 0.14), "-noaccurate_seek"}
	}
	a := append([]string{"-hide_banner", "-nostats", "-loglevel", "error", "-threads", "2"}, input(f, before...)...)
	a = append(a, "-map", "0:"+strconv.Itoa(in.Video.Index), "-c:v", "copy")
	if in.Video.Codec == "hevc" {
		a = append(a, "-tag:v", "hvc1")
	}
	if audio >= 0 {
		a = append(a, "-map", "0:"+strconv.Itoa(audio), "-c:a", "aac", "-ac", "2", "-b:a", "192k")
	}
	// Kurze Stücke, damit der Browser nicht erst auf das nächste Schlüsselbild warten muss.
	return append(a, "-sn", "-dn", "-map_metadata", "-1", "-map_chapters", "-1",
		"-movflags", "frag_keyframe+empty_moov+default_base_moof", "-frag_duration", "500000", "-flush_packets", "1", "-f", "mp4", "pipe:1")
}

// Stream sendet das Video ab at (von Keyframe) mit der Tonspur audio (-1 = ohne) als MP4. Es endet mit der
// Verbindung, bei Stillstand und beim Beenden von SFDockL. Ein Fehler vor dem ersten Byte kommt zurück;
// danach wird die Verbindung abgebrochen, damit der Browser das nicht für das Ende des Films hält.
func (p *Player) Stream(w http.ResponseWriter, r *http.Request, f io.ReadSeeker, in Info, at float64, audio int) error {
	if !p.Ready() {
		return ErrNoTool
	}
	if in.Video == nil {
		return ErrUnreadable
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	defer context.AfterFunc(p.ctx, cancel)()
	if err := p.acquire(ctx); err != nil {
		return err
	}
	defer func() { <-p.slots }()

	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	c, t := p.command(ctx, p.ffmpeg, f, streamArgs(f, in, at, audio))
	out, err := c.StdoutPipe()
	if err != nil {
		return err
	}
	if err := c.Start(); err != nil {
		return err
	}
	p.running.Add(1)
	sent, werr := p.pump(ctx, w, out, cancel)
	if werr != nil {
		cancel()
	}
	err = c.Wait()
	p.running.Add(-1)
	if ctx.Err() == nil {
		p.note("ffmpeg", t, err)
	}
	if err == nil {
		err = werr
	}
	if err != nil && sent {
		panic(http.ErrAbortHandler)
	}
	if err == nil && !sent {
		return ErrUnreadable
	}
	return err
}

// pump kopiert die Ausgabe zum Browser. Kommt idle lang nichts oder nimmt der Browser so lang nichts ab,
// ist Schluss.
func (p *Player) pump(ctx context.Context, w http.ResponseWriter, out io.Reader, cancel func()) (sent bool, err error) {
	rc := http.NewResponseController(w)
	dog := time.AfterFunc(p.idle, cancel)
	defer dog.Stop()
	// Ein Abbruch muss auch ein Schreiben beenden, das am Browser hängt.
	defer context.AfterFunc(ctx, func() { _ = rc.SetWriteDeadline(time.Now()) })()
	buf := make([]byte, 64<<10)
	for {
		n, rerr := out.Read(buf)
		if n > 0 {
			if !sent {
				h := w.Header()
				h.Set("Content-Type", "video/mp4")
				h.Set("Accept-Ranges", "none")
				h.Set("X-Accel-Buffering", "no")
				sent = true
			}
			dog.Reset(p.idle)
			_ = rc.SetWriteDeadline(time.Now().Add(p.idle))
			if err := ctx.Err(); err != nil { // Abbruch kurz vor der neuen Frist
				return sent, err
			}
			if _, err := w.Write(buf[:n]); err != nil {
				return sent, err
			}
			dog.Reset(p.idle)
		}
		if rerr == io.EOF {
			_ = rc.SetWriteDeadline(time.Time{})
			return sent, nil
		}
		if rerr != nil {
			return sent, rerr
		}
	}
}
