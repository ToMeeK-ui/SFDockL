// SPDX-License-Identifier: MIT

package jobs

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/i18n"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/redact"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/sfdl"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/sorting"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
)

// Gründe, warum eine SFDL nicht angenommen wird.
var (
	ErrDuplicate     = errors.New("this SFDL is already in the list")
	ErrAlreadyLoaded = errors.New("a download with this name has already finished")
	ErrNoPassword    = errors.New("no SFDL password matches")
	ErrInvalid       = errors.New("not a valid SFDL file")
)

// AddResult beschreibt die angenommene SFDL.
type AddResult struct {
	Job        *store.Job `json:"job"`
	Warning    string     `json:"warning,omitempty"`     // deutscher Text
	WarningRef *i18n.Ref  `json:"warning_ref,omitempty"` // dasselbe als Schlüssel + Werte
}

// Add nimmt eine SFDL an (Upload, Ordner, API). source sagt woher: upload, watch, api, paste.
// Bei ErrDuplicate oder ErrAlreadyLoaded steht der vorhandene Job im Ergebnis.
func (m *Manager) Add(ctx context.Context, filename string, data []byte, source string) (*AddResult, error) {
	s := m.Settings()
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	if s.Downloads.DuplicateSFDL != "allow" {
		if old, err := m.st.FindByHash(ctx, hash); err == nil {
			return &AddResult{Job: old}, ErrDuplicate
		}
	}
	f, err := sfdl.Parse(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	var pw string
	var pwID int64
	if f.Encrypted {
		list, err := m.st.PasswordsFor(ctx, "")
		if err != nil {
			return nil, err
		}
		values := make([]string, len(list))
		for i, p := range list {
			values[i] = p.Value
		}
		if pw, err = f.Decrypt(values); err != nil {
			return nil, ErrNoPassword
		}
		for _, p := range list {
			if p.Value == pw {
				pwID = p.ID
			}
		}
	}
	if err := f.Validate(); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	remember(f)
	if pwID > 0 {
		_ = m.st.PasswordUsed(ctx, pwID, f.Uploader)
	}
	name := cleanName(f.Name())
	if name == "" {
		name = cleanName(strings.TrimSuffix(filepath.Base(filename), filepath.Ext(filename)))
	}
	if name == "" {
		name = "Download"
	}
	// Gleicher Release noch offen: dieselbe SFDL mit anderen Bytes (z. B. neu verschlüsselt oder nochmal geholt).
	if s.Downloads.DuplicateSFDL != "allow" {
		if old, err := m.st.FindOpenByName(ctx, name); err == nil {
			return &AddResult{Job: old}, ErrDuplicate
		}
	}
	res := &AddResult{}
	if s.Downloads.AlreadyLoaded != "allow" {
		if old, err := m.st.FindDoneByName(ctx, name); err == nil {
			if s.Downloads.AlreadyLoaded == "skip" {
				return &AddResult{Job: old}, ErrAlreadyLoaded
			}
			w := i18n.R("jl.loaded_before", "date", old.Finished)
			res.Warning, res.WarningRef = w.Text(i18n.DE), &w
		}
	}
	var category string
	if s.Sort.Enabled {
		category = sorting.Match(s.Sort.Categories, sorting.Input{Name: name, Uploader: f.Uploader}).Category
	}
	cat, _ := categoryOf(s, category)
	j, err := m.st.CreateJob(ctx, store.NewJob{
		Category: category, Priority: catPriority(s, category), Name: name, Source: source, SFDLName: filepath.Base(filename), SFDLHash: hash, SFDL: data, Password: pw,
		Uploader: f.Uploader, Description: f.Description, Host: redact.Tag(f.Connection.Host),
	})
	if err != nil {
		return nil, err
	}
	// Mit „Erst nur die Dateiliste holen“ hält der Job ohnehin nach dem Einlesen an.
	startPaused := (s.Downloads.StartPaused || cat.StartPaused) && !s.Downloads.PickFiles
	if startPaused {
		j.Status = store.StatusPaused
		_ = m.st.SaveJob(ctx, j)
	}
	m.note(j.ID, "info", i18n.R("jl.accepted", "source", i18n.R("source."+sourceKey(source))))
	if category != "" {
		m.note(j.ID, "info", i18n.R("jl.category", "category", category))
	}
	if startPaused && cat.StartPaused && !s.Downloads.StartPaused {
		m.note(j.ID, "info", i18n.R("jl.cat_paused", "category", category))
	}
	if res.WarningRef != nil {
		m.note(j.ID, "warn", *res.WarningRef)
	}
	res.Job = j
	m.publishJob(j)
	m.poke()
	return res, nil
}

func cleanName(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

// sourceKey: Herkunft als Schlüssel für source.* in den Sprachdateien.
func sourceKey(s string) string {
	switch s {
	case "upload", "watch", "api", "paste":
		return s
	}
	return "api"
}
