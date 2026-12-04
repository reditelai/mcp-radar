// Copyright 2026 Evermind Technologies s.r.o. Licensed under the PolyForm Shield License 1.0.0.

// Package source fetches one source and turns it into items. Each kind of
// source is an adapter with the same output (SPEC.md, Druhy zdrojů). The
// package does not know any particular source.
package source

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"

	"github.com/reditelai/mcp-radar/internal/config"
)

// Item is one piece of news, the same for every kind of source.
type Item struct {
	ID      string    `json:"id"`
	Title   string    `json:"title"`
	Link    string    `json:"link,omitempty"`
	Date    time.Time `json:"date,omitzero"`
	Summary string    `json:"summary,omitempty"`
}

// SummaryLen is the longest summary an item carries. The full text is one
// rd_get_item away; the daily pass stays short (SPEC.md, Úspora tokenů).
const SummaryLen = 400

// MaxBody is the largest response the server reads.
const MaxBody = 8 << 20

// Fetcher does the HTTP requests. Gate is asked before every request and
// may refuse it (politeness limits live with the state, not here).
type Fetcher struct {
	Client     *http.Client
	UserAgent  string
	SecretsDir string
	Gate       func(host string) error
}

// GateError is a request the gate refused (host limits).
type GateError struct{ Err error }

func (e *GateError) Error() string { return e.Err.Error() }
func (e *GateError) Unwrap() error { return e.Err }

// Fetch runs the adapter of the source. since is the date "new since" for
// incremental sources (placeholders {{since}}, {{since_datetime}} and
// {{since_year}}).
func (f *Fetcher) Fetch(ctx context.Context, s *config.Source, since time.Time) ([]Item, error) {
	var (
		items []Item
		err   error
	)
	switch s.Kind {
	case config.KindFeed:
		items, err = f.feed(ctx, s, since)
	case config.KindJSON:
		items, err = f.jsonAPI(ctx, s, since)
	case config.KindSPARQL:
		items, err = f.sparql(ctx, s, since)
	default:
		return nil, fmt.Errorf("neznámý druh zdroje %q", s.Kind)
	}
	if err != nil {
		return nil, err
	}
	return clean(items), nil
}

// expand fills the date placeholders.
func expand(v string, since time.Time) string {
	v = strings.ReplaceAll(v, "{{since_year}}", since.UTC().Format("2006"))
	v = strings.ReplaceAll(v, "{{since_datetime}}", since.UTC().Format(time.RFC3339))
	return strings.ReplaceAll(v, "{{since}}", since.UTC().Format("2006-01-02"))
}

// get does one request through the gate and returns the body.
func (f *Fetcher) do(ctx context.Context, s *config.Source, method, rawURL, contentType string, body io.Reader, accept string) ([]byte, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("neplatná adresa: %v", err)
	}
	if f.Gate != nil {
		if err := f.Gate(strings.ToLower(u.Hostname())); err != nil {
			return nil, &GateError{err}
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", f.UserAgent)
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for k, v := range s.Headers {
		val, err := config.ExpandSecrets(v, f.SecretsDir)
		if err != nil {
			return nil, err
		}
		req.Header.Set(k, val)
	}
	resp, err := f.Client.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // the URL may carry a token in the query
		}
		return nil, fmt.Errorf("spojení selhalo: %v", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxBody+1))
	if err != nil {
		return nil, fmt.Errorf("čtení odpovědi selhalo: %v", err)
	}
	if len(data) > MaxBody {
		return nil, fmt.Errorf("odpověď je větší než %d MB, zdroj zužte", MaxBody>>20)
	}
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		return nil, fmt.Errorf("server hlásí příliš mnoho dotazů (429), zkusí se to příště")
	case resp.StatusCode >= 400:
		return nil, fmt.Errorf("server vrátil %s%s", resp.Status, snippet(data))
	}
	return data, nil
}

func snippet(data []byte) string {
	t := strings.TrimSpace(HTMLText(string(data), 160))
	if t == "" {
		return ""
	}
	return ": " + t
}

// clean trims fields, drops items without an id or a title and keeps the
// first of duplicate ids.
func clean(in []Item) []Item {
	out := in[:0]
	seen := map[string]bool{}
	for _, it := range in {
		it.ID = strings.TrimSpace(it.ID)
		it.Title = squash(it.Title)
		it.Link = strings.TrimSpace(it.Link)
		it.Summary = squash(it.Summary)
		// Many feeds repeat the title at the start of the text.
		if rest, ok := strings.CutPrefix(it.Summary, it.Title); ok && it.Title != "" {
			it.Summary = strings.TrimLeft(rest, " :.-")
		}
		it.Summary = cut(it.Summary, SummaryLen)
		if it.ID == "" || it.Title == "" || seen[it.ID] {
			continue
		}
		seen[it.ID] = true
		out = append(out, it)
	}
	return out
}

// squash collapses whitespace.
func squash(s string) string { return strings.Join(strings.Fields(s), " ") }

// cut shortens s to n runes on a word boundary.
func cut(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	c := string(r[:n])
	if i := strings.LastIndexByte(c, ' '); i > n/2 {
		c = c[:i]
	}
	return c + " …"
}

// Filter keeps items whose title or summary has one of include (when set)
// and none of exclude. Case and diacritics do not matter.
func Filter(items []Item, include, exclude []string) []Item {
	if len(include) == 0 && len(exclude) == 0 {
		return items
	}
	inc, exc := fold(include), fold(exclude)
	out := items[:0:0]
	for _, it := range items {
		text := Fold(it.Title + " " + it.Summary)
		if len(inc) > 0 && !containsAny(text, inc) {
			continue
		}
		if containsAny(text, exc) {
			continue
		}
		out = append(out, it)
	}
	return out
}

func fold(words []string) []string {
	var out []string
	for _, w := range words {
		if w = strings.TrimSpace(Fold(w)); w != "" {
			out = append(out, w)
		}
	}
	return out
}

func containsAny(text string, words []string) bool {
	for _, w := range words {
		if strings.Contains(text, w) {
			return true
		}
	}
	return false
}

// Fold lowercases and strips diacritics ("Změna" -> "zmena").
func Fold(s string) string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	out, _, err := transform.String(t, s)
	if err != nil {
		out = s
	}
	return strings.ToLower(out)
}

// ParseDate reads the date formats sources use. Zero time when none fits.
func ParseDate(v string) time.Time {
	v = strings.TrimSpace(v)
	if v == "" {
		return time.Time{}
	}
	for _, l := range []string{
		time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05", "2006-01-02T15:04:05Z0700",
		"2006-01-02 15:04:05", "2006-01-02", "2006-01-02Z", "2006-01-02-07:00", "2006-01-02+07:00",
		time.RFC1123Z, time.RFC1123, "Mon, 2 Jan 2006 15:04:05 -0700", "Mon, 2 Jan 2006 15:04:05 MST",
		"2. 1. 2006", "2.1.2006", "02.01.2006",
	} {
		if t, err := time.Parse(l, v); err == nil {
			return t
		}
	}
	return time.Time{}
}
