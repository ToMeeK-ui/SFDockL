// SPDX-License-Identifier: MIT

package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/creator"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/ftpdl"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/i18n"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/jobs"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/redact"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/sfdl"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
)

// --- Gespeicherte FTP-Verbindungen (für „SFDL erstellen“) ---

// connView ist eine gespeicherte Verbindung für die Oberfläche. Das Passwort verlässt den Server nie,
// gesetzte Passwörter erscheinen als Maske.
type connView struct {
	ID      int64     `json:"id"`
	Updated time.Time `json:"updated"`
	creator.Conn
}

func (s *Server) savedConn(ctx context.Context, id int64) (creator.Conn, error) {
	sc, err := s.st.Conn(ctx, id)
	if err != nil {
		return creator.Conn{}, err
	}
	var c creator.Conn
	if err := json.Unmarshal([]byte(sc.Data), &c); err != nil {
		return creator.Conn{}, err
	}
	c.Name = sc.Name
	c.Clean()
	return c, nil
}

func (s *Server) listConns(w http.ResponseWriter, r *http.Request) {
	list, err := s.st.Conns(r.Context())
	if err != nil {
		s.storeErr(w, err)
		return
	}
	out := make([]connView, 0, len(list))
	for _, sc := range list {
		var c creator.Conn
		if json.Unmarshal([]byte(sc.Data), &c) != nil {
			continue
		}
		c.Name = sc.Name
		c.Clean()
		if c.Pass != "" {
			c.Pass = config.Mask
		}
		out = append(out, connView{ID: sc.ID, Updated: sc.Updated, Conn: c})
	}
	writeJSON(w, http.StatusOK, out)
}

// saveConn legt an (POST) oder ändert (PUT /{id}). Passwort = Maske heißt: bisheriges behalten.
func (s *Server) saveConn(w http.ResponseWriter, r *http.Request) {
	var id int64
	if r.PathValue("id") != "" {
		var ok bool
		if id, ok = pathID(w, r); !ok {
			return
		}
	}
	var c creator.Conn
	if !readJSON(w, r, &c) {
		return
	}
	if id > 0 && c.Pass == config.Mask {
		old, err := s.savedConn(r.Context(), id)
		if err != nil {
			s.storeErr(w, err)
			return
		}
		c.Pass = old.Pass
	}
	c.Clean()
	if err := c.Validate(true); err != nil {
		s.createErr(w, err)
		return
	}
	name := c.Name
	c.Name = ""
	data, _ := json.Marshal(c)
	id, err := s.st.SaveConn(r.Context(), store.SavedConn{ID: id, Name: name, Data: string(data)})
	if err != nil {
		s.storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"id": id})
}

func (s *Server) deleteConn(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.st.DeleteConn(r.Context(), id); err != nil {
		s.storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// connIn: eine gespeicherte Verbindung (id), eine eingegebene (conn) oder beides – dann gilt die
// Eingabe, und ein maskiertes Passwort kommt aus der gespeicherten.
type connIn struct {
	ID   int64         `json:"id"`
	Conn *creator.Conn `json:"conn"`
}

func (s *Server) resolveConn(ctx context.Context, in connIn) (creator.Conn, error) {
	var c creator.Conn
	if in.ID > 0 {
		saved, err := s.savedConn(ctx, in.ID)
		if err != nil {
			return c, err
		}
		c = saved
		if in.Conn != nil {
			pass := in.Conn.Pass
			c = *in.Conn
			if pass == config.Mask {
				c.Pass = saved.Pass
			}
		}
	} else if in.Conn != nil {
		c = *in.Conn
	}
	if c.Pass == config.Mask {
		c.Pass = ""
	}
	c.Clean()
	return c, c.Validate(false)
}

// --- Durchsuchen und Erstellen ---

func (s *Server) browse(w http.ResponseWriter, r *http.Request) {
	var in struct {
		connIn
		Path string `json:"path"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	c, err := s.resolveConn(r.Context(), in.connIn)
	if err != nil {
		s.createErr(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	l, err := creator.Browse(ctx, s.dial(), c, s.m.Settings(), in.Path)
	if err != nil {
		s.createErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, l)
}

// createOut ist die fertige SFDL. Action queue legt sie zusätzlich als Job an.
type createOut struct {
	*creator.Result
	SFDL   string        `json:"sfdl"`
	Queued *uploadResult `json:"queued,omitempty"`
}

func (s *Server) createSFDL(w http.ResponseWriter, r *http.Request) {
	var in struct {
		connIn
		creator.Request
		Queue bool `json:"queue"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	c, err := s.resolveConn(r.Context(), in.connIn)
	if err != nil {
		s.createErr(w, err)
		return
	}
	set := s.m.Settings()
	if in.Request.Password == config.Mask {
		in.Request.Password = set.Create.Password
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()
	res, err := creator.Build(ctx, s.dial(), c, set, in.Request)
	if err != nil {
		s.createErr(w, err)
		return
	}
	out := createOut{Result: res, SFDL: string(res.Data)}
	if in.Queue {
		q := uploadResult{File: res.Filename}
		// Damit der neue Job sich entschlüsseln lässt, kommt ein eigenes Passwort in die Liste.
		if res.Password != "" && res.Password != sfdl.DefaultPassword {
			if _, err := s.st.AddPassword(r.Context(), res.Password, i18n.T(i18n.DE, "create.pw_note", nil)); err != nil {
				s.storeErr(w, err)
				return
			}
		}
		ar, err := s.m.Add(r.Context(), res.Filename, res.Data, "create")
		if ar != nil {
			q.Job, q.Warning, q.WarningRef = ar.Job, ar.Warning, ar.WarningRef
		}
		switch {
		case err == nil:
		case errors.Is(err, jobs.ErrDuplicate):
			q.Code = "duplicate"
		case errors.Is(err, jobs.ErrAlreadyLoaded):
			q.Code = "already_loaded"
		default:
			s.log.Error("Adding created SFDL failed", "err", err)
			q.Code = "internal"
		}
		if q.Code != "" {
			q.Error = i18n.T(i18n.DE, "code."+q.Code, i18n.Args{"file": res.Filename})
		}
		out.Queued = &q
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) dial() creator.Dialer {
	if s.Dial != nil {
		return s.Dial
	}
	return creator.Dial
}

// createErr übersetzt Fehler beim Erstellen. FTP-Fehler werden geschwärzt (Server, Zugang, Ordner).
func (s *Server) createErr(w http.ResponseWriter, err error) {
	var ve config.ValidationError
	switch {
	case errors.As(err, &ve):
		fields := map[string]i18n.Ref{}
		for _, f := range ve {
			fields[f.Field] = f.Ref
		}
		failFields(w, "check_fields", fields)
	case errors.Is(err, store.ErrNotFound):
		fail(w, http.StatusNotFound, "not_found")
	case errors.Is(err, creator.ErrNoPackages):
		fail(w, http.StatusUnprocessableEntity, "create_no_packages")
	case errors.Is(err, creator.ErrEmptyPkg):
		fail(w, http.StatusUnprocessableEntity, "create_empty_pkg")
	case errors.Is(err, creator.ErrBulkFile):
		fail(w, http.StatusUnprocessableEntity, "create_bulk_file")
	case errors.Is(err, creator.ErrNoFiles):
		fail(w, http.StatusUnprocessableEntity, "create_no_files")
	case errors.Is(err, creator.ErrVerify):
		s.log.Error("Created SFDL failed the check", "err", err)
		fail(w, http.StatusInternalServerError, "create_verify")
	default:
		detail := redact.Default.Clean(err.Error())
		s.log.Debug("FTP error while creating SFDL", "err", detail)
		code := "ftp_other"
		switch ftpdl.Classify(err) {
		case ftpdl.KindAuth:
			code = "ftp_auth"
		case ftpdl.KindNotFound:
			code = "ftp_not_found"
		case ftpdl.KindServerFull:
			code = "ftp_full"
		case ftpdl.KindConnection, ftpdl.KindStalled:
			code = "ftp_connection"
		}
		fail(w, http.StatusBadGateway, code, "detail", strings.TrimSpace(detail))
	}
}
