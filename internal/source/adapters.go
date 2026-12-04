// Copyright 2026 Evermind Technologies s.r.o. Licensed under the PolyForm Shield License 1.0.0.

package source

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/mmcdole/gofeed"

	"github.com/reditelai/mcp-radar/internal/config"
)

// feed reads RSS or Atom.
func (f *Fetcher) feed(ctx context.Context, s *config.Source, since time.Time) ([]Item, error) {
	data, err := f.do(ctx, s, http.MethodGet, expand(s.URL, since), "", nil,
		"application/rss+xml, application/atom+xml, application/xml;q=0.9, text/xml;q=0.8, */*;q=0.5")
	if err != nil {
		return nil, err
	}
	feed, err := gofeed.NewParser().Parse(bytes.NewReader(data))
	if err != nil {
		if looksHTML(data) {
			return nil, &NotFeedError{URL: expand(s.URL, since), Page: data}
		}
		return nil, fmt.Errorf("nejde přečíst jako RSS ani Atom: %v", err)
	}
	var items []Item
	for _, e := range feed.Items {
		it := Item{
			ID:    e.GUID,
			Title: HTMLText(e.Title, 0),
			Link:  e.Link,
		}
		if it.ID == "" {
			it.ID = it.Link
		}
		if it.ID == "" {
			it.ID = hashID(e.Title + "|" + e.Published)
		}
		switch {
		case e.PublishedParsed != nil:
			it.Date = *e.PublishedParsed
		case e.UpdatedParsed != nil:
			it.Date = *e.UpdatedParsed
		}
		text := e.Description
		if text == "" {
			text = e.Content
		}
		it.Summary = HTMLText(text, SummaryLen*2)
		items = append(items, it)
	}
	return items, nil
}

func hashID(s string) string {
	h := sha256.Sum256([]byte(s))
	return "h:" + hex.EncodeToString(h[:8])
}

// sparql sends the query by GET (the SPARQL protocol; some endpoints only
// accept GET) and reads SPARQL JSON results. A very long query goes by POST,
// because servers cut long URLs.
func (f *Fetcher) sparql(ctx context.Context, s *config.Source, since time.Time) ([]Item, error) {
	const accept = "application/sparql-results+json"
	endpoint := expand(s.URL, since)
	form := url.Values{"query": {expand(s.Query, since)}}.Encode()
	var (
		data []byte
		err  error
	)
	if len(form) <= 4000 {
		sep := "?"
		if strings.Contains(endpoint, "?") {
			sep = "&"
		}
		data, err = f.do(ctx, s, http.MethodGet, endpoint+sep+form, "", nil, accept)
	} else {
		data, err = f.do(ctx, s, http.MethodPost, endpoint, "application/x-www-form-urlencoded", strings.NewReader(form), accept)
	}
	if err != nil {
		return nil, err
	}
	var res struct {
		Results struct {
			Bindings []map[string]struct {
				Value string `json:"value"`
			} `json:"bindings"`
		} `json:"results"`
	}
	if err := json.Unmarshal(data, &res); err != nil {
		return nil, fmt.Errorf("odpověď není SPARQL JSON: %v%s", err, snippet(data))
	}
	rows := make([]map[string]any, 0, len(res.Results.Bindings))
	for _, b := range res.Results.Bindings {
		row := map[string]any{}
		for k, v := range b {
			row[k] = v.Value
		}
		rows = append(rows, row)
	}
	return mapRows(rows, s.Fields), nil
}

// jsonAPI gets the URL and maps the array at s.Items.
func (f *Fetcher) jsonAPI(ctx context.Context, s *config.Source, since time.Time) ([]Item, error) {
	data, err := f.do(ctx, s, http.MethodGet, expand(s.URL, since), "", nil, "application/json")
	if err != nil {
		return nil, err
	}
	var doc any
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("odpověď není JSON: %v%s", err, snippet(data))
	}
	arr, ok := Path(doc, s.Items).([]any)
	if !ok {
		where := s.Items
		if where == "" {
			where = "kořen odpovědi"
		}
		return nil, fmt.Errorf("na místě %q není seznam položek", where)
	}
	rows := make([]map[string]any, 0, len(arr))
	for _, e := range arr {
		rows = append(rows, map[string]any{"": e})
	}
	return mapRows(rows, s.Fields), nil
}

// mapRows turns rows into items. For JSON, the row is under "" and the
// field paths go into it; for SPARQL a field is a variable name.
func mapRows(rows []map[string]any, fl *config.Fields) []Item {
	get := func(row map[string]any, p string) string {
		if p == "" {
			return ""
		}
		var v any
		if inner, ok := row[""]; ok {
			v = Path(inner, p)
		} else {
			v = row[p]
		}
		return scalar(v)
	}
	items := make([]Item, 0, len(rows))
	for _, r := range rows {
		items = append(items, Item{
			ID:      get(r, fl.ID),
			Title:   HTMLText(get(r, fl.Title), 0),
			Link:    get(r, fl.Link),
			Date:    ParseDate(get(r, fl.Date)),
			Summary: HTMLText(get(r, fl.Summary), SummaryLen*2),
		})
	}
	return items
}

// Path walks a dot path ("data.items", "a.0.b") in decoded JSON. Empty
// path is the value itself.
func Path(v any, p string) any {
	if p == "" {
		return v
	}
	for _, k := range strings.Split(p, ".") {
		switch t := v.(type) {
		case map[string]any:
			v = t[k]
		case []any:
			i, err := strconv.Atoi(k)
			if err != nil || i < 0 || i >= len(t) {
				return nil
			}
			v = t[i]
		default:
			return nil
		}
	}
	return v
}

func scalar(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case json.Number:
		return t.String()
	case bool:
		return strconv.FormatBool(t)
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	default:
		b, _ := json.Marshal(t)
		return string(b)
	}
}
