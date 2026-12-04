// Copyright 2026 Evermind Technologies s.r.o. Licensed under the PolyForm Shield License 1.0.0.

// Package config loads system/radar.json: the list of sources and the
// politeness limits per host. The server knows kinds of sources, never
// particular ones (SPEC.md, Obecnost). Errors are in Czech: a person reads
// them in the log, the assistant passes them on.
package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Kinds of sources. Each has its own adapter with the same output.
const (
	KindFeed   = "feed"   // RSS or Atom
	KindJSON   = "json"   // REST API returning JSON
	KindSPARQL = "sparql" // SPARQL endpoint returning SPARQL JSON results
)

// Defaults and caps. The caps hold even when the config asks for more: the
// code keeps public endpoints safe, not the assistant (SPEC.md, Šetrnost).
const (
	DefaultMaxItems   = 30
	MaxMaxItems       = 200
	DefaultEveryHours = 20
	MinEveryHours     = 1
	DefaultPerDay     = 30
	MaxPerDay         = 500
	DefaultGapSeconds = 3
	MinGapSeconds     = 1
)

// Fields maps a result row (SPARQL variable or JSON path) to an item.
type Fields struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Link    string `json:"link,omitempty"`
	Date    string `json:"date,omitempty"`
	Summary string `json:"summary,omitempty"`
}

// Source is one watched source.
type Source struct {
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	Why        string            `json:"why"`
	Kind       string            `json:"kind"`
	URL        string            `json:"url"`
	Query      string            `json:"query,omitempty"`
	Items      string            `json:"items,omitempty"`
	Fields     *Fields           `json:"fields,omitempty"`
	Headers    map[string]string `json:"headers,omitempty"`
	Include    []string          `json:"include,omitempty"`
	Exclude    []string          `json:"exclude,omitempty"`
	MaxItems   int               `json:"max_items,omitempty"`
	EveryHours int               `json:"every_hours,omitempty"`
	Disabled   bool              `json:"disabled,omitempty"`
}

// Host holds the politeness limits for one host.
type Host struct {
	PerDay     int `json:"per_day,omitempty"`
	GapSeconds int `json:"gap_seconds,omitempty"`
}

// Config is system/radar.json.
type Config struct {
	Sources []Source        `json:"sources"`
	Hosts   map[string]Host `json:"hosts,omitempty"`
	Report  Report          `json:"report,omitzero"`

	// Path of the file it was loaded from (not in JSON).
	Path string `json:"-"`
}

var idRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// Report is the user's choice of when and where the news comes (SPEC.md,
// Hlášení). The server only decides whether today is a report day; where
// to deliver is for the assistant.
type Report struct {
	In        string   `json:"in,omitempty"`         // brief (default): a point of the morning brief; own: its own message
	Days      []string `json:"days,omitempty"`       // mon..sun; default mon
	Time      string   `json:"time,omitempty"`       // HH:MM, due from that time on a report day; default any time
	Channels  []string `json:"channels,omitempty"`   // chat, mail, whatsapp; default chat
	WhenEmpty string   `json:"when_empty,omitempty"` // silent (default) or say
}

var weekdays = map[string]time.Weekday{"sun": time.Sunday, "mon": time.Monday, "tue": time.Tuesday,
	"wed": time.Wednesday, "thu": time.Thursday, "fri": time.Friday, "sat": time.Saturday}

// ReportDays returns the report weekdays, Monday when none are set.
func (r Report) ReportDays() map[time.Weekday]bool {
	out := map[time.Weekday]bool{}
	for _, d := range r.Days {
		out[weekdays[d]] = true
	}
	if len(out) == 0 {
		out[time.Monday] = true
	}
	return out
}

// Effective fills the defaults, for showing to the assistant.
func (r Report) Effective() Report {
	if len(r.Days) == 0 {
		r.Days = []string{"mon"}
	}
	if len(r.Channels) == 0 {
		r.Channels = []string{"chat"}
	}
	if r.WhenEmpty == "" {
		r.WhenEmpty = "silent"
	}
	if r.In == "" {
		r.In = "brief"
	}
	return r
}

// Minutes is Time as minutes after midnight, 0 when unset.
func (r Report) Minutes() int {
	t, err := time.Parse("15:04", r.Time)
	if err != nil {
		return 0
	}
	return t.Hour()*60 + t.Minute()
}

func (r Report) validate() error {
	if r.In != "" && r.In != "brief" && r.In != "own" {
		return fmt.Errorf("report.in: %q, povolené je brief (bod ranního přehledu) nebo own (samostatná zpráva)", r.In)
	}
	if _, err := time.Parse("15:04", r.Time); r.Time != "" && err != nil {
		return fmt.Errorf("report.time: %q není čas ve tvaru HH:MM", r.Time)
	}
	for _, d := range r.Days {
		if _, ok := weekdays[d]; !ok {
			return fmt.Errorf("report.days: %q není den, použijte mon, tue, wed, thu, fri, sat, sun", d)
		}
	}
	for _, c := range r.Channels {
		if strings.TrimSpace(c) == "" {
			return fmt.Errorf("report.channels: prázdná položka")
		}
	}
	if r.WhenEmpty != "" && r.WhenEmpty != "silent" && r.WhenEmpty != "say" {
		return fmt.Errorf("report.when_empty: %q, povolené je silent nebo say", r.WhenEmpty)
	}
	return nil
}

// secretRe matches {{secret:name}} in header values.
var secretRe = regexp.MustCompile(`\{\{secret:([^}]*)\}\}`)

// Load reads and validates the config. A missing file is an empty config:
// a fresh installation has no sources until the setup adds some.
func Load(path string) (*Config, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(abs)
	if os.IsNotExist(err) {
		return &Config{Path: abs}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("nejde přečíst %s: %v", abs, err)
	}
	c, err := Parse(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %v", abs, err)
	}
	c.Path = abs
	return c, nil
}

// Parse validates the JSON of a whole config.
func Parse(data []byte) (*Config, error) {
	var c Config
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("neplatný JSON: %v", err)
	}
	seen := map[string]bool{}
	for i := range c.Sources {
		s := &c.Sources[i]
		if err := s.Validate(); err != nil {
			return nil, err
		}
		if seen[s.ID] {
			return nil, fmt.Errorf("zdroj %q je v seznamu dvakrát", s.ID)
		}
		seen[s.ID] = true
	}
	if err := c.Report.validate(); err != nil {
		return nil, err
	}
	for h, l := range c.Hosts {
		if h == "" || strings.ContainsAny(h, "/:") {
			return nil, fmt.Errorf("hosts: %q není název serveru (jen třeba opendata.example.cz)", h)
		}
		if l.PerDay < 0 || l.GapSeconds < 0 {
			return nil, fmt.Errorf("hosts.%s: limity nesmí být záporné", h)
		}
	}
	return &c, nil
}

// ParseSource validates one source given as JSON (rd_check before adding).
func ParseSource(data []byte) (*Source, error) {
	var s Source
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil {
		return nil, fmt.Errorf("neplatný JSON zdroje: %v", err)
	}
	if s.ID == "" {
		s.ID = "test"
	}
	if s.Name == "" {
		s.Name = s.ID
	}
	if err := s.Validate(); err != nil {
		return nil, err
	}
	return &s, nil
}

// Validate checks one source.
func (s *Source) Validate() error {
	if !idRe.MatchString(s.ID) {
		return fmt.Errorf("zdroj %q: id smí mít jen malá písmena bez diakritiky, číslice a pomlčky (nejvýš 63 znaků)", s.ID)
	}
	p := "zdroj " + s.ID + ": "
	if strings.TrimSpace(s.Name) == "" {
		return fmt.Errorf("%schybí name", p)
	}
	u, err := url.Parse(strings.NewReplacer("{{since}}", "x", "{{since_datetime}}", "x", "{{since_year}}", "x").Replace(s.URL))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return fmt.Errorf("%surl musí být celá adresa http(s)://", p)
	}
	switch s.Kind {
	case KindFeed:
		if s.Query != "" || s.Items != "" || s.Fields != nil {
			return fmt.Errorf("%sfeed nebere query, items ani fields", p)
		}
	case KindSPARQL:
		if strings.TrimSpace(s.Query) == "" {
			return fmt.Errorf("%ssparql potřebuje query", p)
		}
		if s.Items != "" {
			return fmt.Errorf("%ssparql nebere items (řádky jsou results.bindings)", p)
		}
		if err := s.Fields.validate(); err != nil {
			return fmt.Errorf("%s%v", p, err)
		}
	case KindJSON:
		if s.Query != "" {
			return fmt.Errorf("%sjson nebere query, parametry patří do url", p)
		}
		if err := s.Fields.validate(); err != nil {
			return fmt.Errorf("%s%v", p, err)
		}
	default:
		return fmt.Errorf("%skind musí být feed, json nebo sparql, ne %q", p, s.Kind)
	}
	for k, v := range s.Headers {
		if k == "" || strings.ContainsAny(k, " :\r\n") {
			return fmt.Errorf("%sneplatná hlavička %q", p, k)
		}
		for _, m := range secretRe.FindAllStringSubmatch(v, -1) {
			if !validSecretName(m[1]) {
				return fmt.Errorf("%sklíč {{secret:%s}}: jen název souboru ve složce s klíči, bez cesty", p, m[1])
			}
		}
		if strings.ContainsAny(v, "\r\n") {
			return fmt.Errorf("%shlavička %s obsahuje konec řádku", p, k)
		}
	}
	if s.MaxItems < 0 || s.EveryHours < 0 {
		return fmt.Errorf("%smax_items a every_hours nesmí být záporné", p)
	}
	return nil
}

func (f *Fields) validate() error {
	if f == nil || f.ID == "" || f.Title == "" {
		return fmt.Errorf("fields potřebuje aspoň id a title")
	}
	return nil
}

func validSecretName(n string) bool {
	return n != "" && n != "." && n != ".." && !strings.ContainsAny(n, `/\`) && filepath.Base(n) == n
}

// Limit returns max_items with the default and the cap applied.
func (s *Source) Limit() int {
	switch {
	case s.MaxItems == 0:
		return DefaultMaxItems
	case s.MaxItems > MaxMaxItems:
		return MaxMaxItems
	}
	return s.MaxItems
}

// Every returns every_hours with the default and the floor applied.
func (s *Source) Every() int {
	switch {
	case s.EveryHours == 0:
		return DefaultEveryHours
	case s.EveryHours < MinEveryHours:
		return MinEveryHours
	}
	return s.EveryHours
}

// Incremental says whether the source asks for news since a date. Such
// sources forget old ids sooner (SPEC.md, Retence stavu).
func (s *Source) Incremental() bool {
	return strings.Contains(s.URL, "{{since") || strings.Contains(s.Query, "{{since")
}

// Fingerprint changes when what the source fetches changes. A changed
// source starts again: what it returns now is marked seen, so narrowing or
// widening a query does not flood the user with old items.
func (s *Source) Fingerprint() string {
	b, _ := json.Marshal([]any{s.Kind, s.URL, s.Query, s.Items, s.Fields})
	return string(b)
}

// HostLimits returns the limits for a host with defaults and caps applied.
func (c *Config) HostLimits(host string) Host {
	l := c.Hosts[strings.ToLower(host)]
	if l.PerDay == 0 {
		l.PerDay = DefaultPerDay
	}
	if l.PerDay > MaxPerDay {
		l.PerDay = MaxPerDay
	}
	if l.GapSeconds < MinGapSeconds {
		if l.GapSeconds == 0 {
			l.GapSeconds = DefaultGapSeconds
		} else {
			l.GapSeconds = MinGapSeconds
		}
	}
	return l
}

// Source finds a source by id.
func (c *Config) Source(id string) *Source {
	for i := range c.Sources {
		if c.Sources[i].ID == id {
			return &c.Sources[i]
		}
	}
	return nil
}

// ExpandSecrets replaces {{secret:name}} in a header value with the trimmed
// content of that file in dir. The value never leaves the HTTP request.
func ExpandSecrets(v, dir string) (string, error) {
	var ferr error
	out := secretRe.ReplaceAllStringFunc(v, func(m string) string {
		name := secretRe.FindStringSubmatch(m)[1]
		if !validSecretName(name) {
			ferr = fmt.Errorf("klíč %q: jen název souboru", name)
			return ""
		}
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			ferr = fmt.Errorf("klíč %s chybí ve složce s klíči (%s): uživatel ho tam musí vložit sám", name, dir)
			return ""
		}
		return strings.TrimSpace(string(b))
	})
	return out, ferr
}
