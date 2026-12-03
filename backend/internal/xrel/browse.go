// SPDX-License-Identifier: MIT

package xrel

import (
	"context"
	"net/url"
	"strconv"
	"strings"
)

// Title ist ein Eintrag bei xREL (Serie, Film …), z. B. aus der Suche.
type Title struct {
	ID    string `json:"id"`
	Type  string `json:"type"`
	Title string `json:"title"`
	Alt   string `json:"alt_title,omitempty"`
	Link  string `json:"link,omitempty"`
	Genre string `json:"genre,omitempty"`
	IMDb  string `json:"imdb,omitempty"`
}

// Rel ist ein Release eines Titels (Scene oder P2P).
type Rel struct {
	ID      string
	Dirname string
	Link    string
	Season  int
	Episode int
	Time    int64 // Unix-Sekunden
	Lang    string
	Video   string // Scene: video_type, P2P: Kategorie (HD-1080p …)
	SizeMB  int64
	P2P     bool
}

// Page ist eine Seite der Releases eines Titels.
type Page struct {
	List  []Rel
	Pages int // Zahl der Seiten insgesamt
}

func (c *Client) base(alternate bool) string {
	switch {
	case c.Base != "":
		return c.Base
	case alternate:
		return Alternate
	}
	return Main
}

// validID: IDs bei xREL sind kurze Hex-Werte.
func validID(id string) bool {
	if id == "" || len(id) > 32 {
		return false
	}
	return strings.Trim(strings.ToLower(id), "0123456789abcdef") == ""
}

// Search sucht Titel einer Art (tv, movie …; leer = alle).
func (c *Client) Search(ctx context.Context, alternate bool, q, kind string) ([]Title, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return nil, nil
	}
	v := url.Values{"q": {q}, "limit": {"25"}}
	if kind != "" {
		v.Set("type", kind)
	}
	var out struct {
		Results []struct {
			extRef
			Genre string `json:"genre"`
			Alt   string `json:"alt_title"`
		} `json:"results"`
	}
	found, err := c.get(ctx, c.base(alternate)+"/search/ext_info.json?"+v.Encode(), &out)
	if err != nil || !found {
		return nil, err
	}
	list := make([]Title, 0, len(out.Results))
	for _, r := range out.Results {
		if !validID(r.ID) {
			continue
		}
		list = append(list, Title{ID: r.ID, Type: strings.ToLower(r.Type), Title: clean(r.Title), Alt: clean(r.Alt),
			Link: safeLink(r.Link), Genre: clean(r.Genre), IMDb: imdbOf(r.URIs)})
	}
	return list, nil
}

// Releases liefert eine Seite (ab 1, je 100) der Scene- oder P2P-Releases eines Titels, neueste zuerst.
func (c *Client) Releases(ctx context.Context, alternate bool, id string, p2p bool, page int) (*Page, error) {
	if !validID(id) {
		return nil, ErrBadID
	}
	page = max(page, 1)
	base := c.base(alternate)
	var out struct {
		Pagination struct {
			Total flexNum `json:"total_pages"`
		} `json:"pagination"`
		List []struct {
			ID        string  `json:"id"`
			Dirname   string  `json:"dirname"`
			Link      string  `json:"link_href"`
			Time      flexNum `json:"time"`
			PubTime   flexNum `json:"pub_time"`
			TVSeason  flexNum `json:"tv_season"`
			TVEpisode flexNum `json:"tv_episode"`
			Video     string  `json:"video_type"`
			Size      struct {
				Number flexNum `json:"number"`
				Unit   string  `json:"unit"`
			} `json:"size"`
			SizeMB flexNum `json:"size_mb"`
			Flags  struct {
				English bool `json:"english"`
			} `json:"flags"`
			MainLang string `json:"main_lang"`
			Category struct {
				SubCat string `json:"sub_cat"`
			} `json:"category"`
		} `json:"list"`
	}
	var u string
	if p2p {
		u = base + "/p2p/releases.json?" + url.Values{"ext_info_id": {id}, "per_page": {"100"}, "page": {strconv.Itoa(page)}}.Encode()
	} else {
		u = base + "/release/ext_info.json?" + url.Values{"id": {id}, "per_page": {"100"}, "page": {strconv.Itoa(page)}}.Encode()
	}
	found, err := c.get(ctx, u, &out)
	if err != nil {
		return nil, err
	}
	pg := &Page{Pages: int(out.Pagination.Total)}
	if !found {
		return pg, nil
	}
	for _, r := range out.List {
		d := strings.TrimSpace(r.Dirname)
		if d == "" || r.ID == "" || len(d) > 300 {
			continue
		}
		x := Rel{ID: clean(r.ID), Dirname: d, Link: safeLink(r.Link), Season: int(r.TVSeason), Episode: int(r.TVEpisode), P2P: p2p}
		if p2p {
			x.Time, x.Lang, x.Video, x.SizeMB = int64(r.PubTime), strings.ToLower(clean(r.MainLang)), clean(r.Category.SubCat), int64(r.SizeMB)
		} else {
			x.Time, x.Video, x.SizeMB = int64(r.Time), clean(r.Video), sizeMB(float64(r.Size.Number), r.Size.Unit)
			x.Lang = "german" // Scene-Releases bei xREL sind deutsch oder (mit Kennzeichen) englisch
			if r.Flags.English {
				x.Lang = "english"
			}
		}
		pg.List = append(pg.List, x)
	}
	return pg, nil
}
