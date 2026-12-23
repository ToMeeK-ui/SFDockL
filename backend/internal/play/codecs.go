// SPDX-License-Identifier: MIT

package play

import (
	"fmt"
	"path"
	"strings"
)

// stream ist eine Spur, wie ffprobe sie meldet.
type stream struct {
	Index    int    `json:"index"`
	Type     string `json:"codec_type"`
	Codec    string `json:"codec_name"`
	Profile  string `json:"profile"`
	Level    int    `json:"level"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	Channels int    `json:"channels"`
	Tags     struct {
		Lang  string `json:"language"`
		Title string `json:"title"`
	} `json:"tags"`
	Disposition struct {
		Cover int `json:"attached_pic"`
	} `json:"disposition"`
}

// codecs baut die Kennung (RFC 6381), mit der der Browser sagt, ob er die Spur kann.
func (s stream) codecs() string {
	switch s.Codec {
	case "h264":
		p, ok := map[string]string{"Constrained Baseline": "42E0", "Baseline": "4200", "Main": "4D00", "High": "6400", "High 10": "6E00"}[s.Profile]
		if !ok || s.Level <= 0 {
			return ""
		}
		return fmt.Sprintf("avc1.%s%02X", p, s.Level)
	case "hevc":
		if s.Level <= 0 {
			return ""
		}
		switch s.Profile {
		case "Main":
			return fmt.Sprintf("hvc1.1.6.L%d.B0", s.Level)
		case "Main 10":
			return fmt.Sprintf("hvc1.2.4.L%d.B0", s.Level)
		}
	case "av1":
		return "av01.0.08M.08"
	case "vp9":
		return "vp09.00.40.08"
	case "aac":
		return "mp4a.40.2"
	case "mp3":
		return "mp4a.6B"
	case "ac3":
		return "ac-3"
	case "eac3":
		return "ec-3"
	case "opus", "vorbis", "flac":
		return s.Codec
	}
	return ""
}

// mime: Container, die ein Browser direkt abspielen kann.
func mime(format string) string {
	switch {
	case strings.Contains(format, "matroska"):
		return "video/x-matroska"
	case strings.Contains(format, "mp4"):
		return "video/mp4"
	}
	return ""
}

// MimeByName: Container nach der Endung, für den Betrieb ohne ffprobe und die direkte Auslieferung.
func MimeByName(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".mkv":
		return "video/x-matroska"
	case ".mp4", ".mov":
		return "video/mp4"
	}
	return ""
}
