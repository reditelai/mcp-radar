// Copyright 2026 Evermind Technologies s.r.o. Licensed under the PolyForm Shield License 1.0.0.

package source

import (
	"bytes"
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/html"

	"github.com/reditelai/mcp-radar/internal/config"
)

// NotFeedError means the feed URL returned a web page. Many sites have a
// feed that is not linked visibly (WordPress on /feed/); Discover finds it.
type NotFeedError struct {
	URL  string
	Page []byte
}

func (e *NotFeedError) Error() string {
	return "na adrese je webová stránka, ne kanál RSS nebo Atom; rd_check zkusí kanál webu najít"
}

// maxTries caps the requests Discover makes, the host limits apply too.
const maxTries = 6

// commonPaths are where sites usually keep their feed.
var commonPaths = []string{"/feed/", "/rss", "/rss.xml", "/feed.xml", "/atom.xml", "/index.xml"}

// Discover looks for the feed of the web page in nf: feeds the page links
// in its head first, then the usual addresses. It returns the first URL
// that reads as a feed with items, and those items. Empty URL when none.
func (f *Fetcher) Discover(ctx context.Context, s *config.Source, nf *NotFeedError) (string, []Item, error) {
	base, err := url.Parse(nf.URL)
	if err != nil {
		return "", nil, err
	}
	var cands []string
	seen := map[string]bool{nf.URL: true}
	add := func(u string) {
		if !seen[u] {
			seen[u] = true
			cands = append(cands, u)
		}
	}
	for _, href := range feedLinks(nf.Page) {
		if u, err := base.Parse(href); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
			add(u.String())
		}
	}
	for _, p := range commonPaths {
		add((&url.URL{Scheme: base.Scheme, Host: base.Host, Path: p}).String())
	}
	if len(cands) > maxTries {
		cands = cands[:maxTries]
	}
	for _, c := range cands {
		try := *s
		try.URL = c
		try.Kind = config.KindFeed
		items, err := f.Fetch(ctx, &try, time.Time{})
		var ge *GateError
		switch {
		case err == nil && len(items) > 0:
			return c, items, nil
		case errors.As(err, &ge):
			return "", nil, err // host budget: stop, do not hammer the site
		}
	}
	return "", nil, nil
}

// feedLinks returns href of <link rel="alternate"> with an RSS or Atom type.
func feedLinks(page []byte) []string {
	var out []string
	z := html.NewTokenizer(bytes.NewReader(page))
	for {
		switch z.Next() {
		case html.ErrorToken:
			return out
		case html.StartTagToken, html.SelfClosingTagToken:
			t := z.Token()
			if t.Data == "body" {
				return out
			}
			if t.Data != "link" {
				continue
			}
			var rel, typ, href string
			for _, a := range t.Attr {
				switch strings.ToLower(a.Key) {
				case "rel":
					rel = strings.ToLower(a.Val)
				case "type":
					typ = strings.ToLower(a.Val)
				case "href":
					href = strings.TrimSpace(a.Val)
				}
			}
			if strings.Contains(rel, "alternate") && href != "" &&
				(strings.Contains(typ, "rss") || strings.Contains(typ, "atom")) {
				out = append(out, href)
			}
		}
	}
}

func looksHTML(data []byte) bool {
	head := strings.ToLower(string(data[:min(len(data), 1024)]))
	return strings.Contains(head, "<!doctype html") || strings.Contains(head, "<html")
}
