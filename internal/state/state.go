// Copyright 2026 Evermind Technologies s.r.o. Licensed under the PolyForm Shield License 1.0.0.

// Package state keeps what the user has already seen, per source, in one
// JSON file next to the config. It must not grow with time: ids that left
// the source are forgotten after a retention (SPEC.md, Retence stavu).
package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/reditelai/mcp-radar/internal/source"
)

// Retention of ids that are no longer in the source.
const (
	FeedRetention        = 90 * 24 * time.Hour // feeds sometimes bring old items back
	IncrementalRetention = 14 * 24 * time.Hour // "since" queries cover only a few days of overlap
	HostWindow           = 24 * time.Hour
)

// Source is the state of one source.
type Source struct {
	Fingerprint  string               `json:"fingerprint"`
	LastAttempt  time.Time            `json:"last_attempt,omitzero"`
	LastSuccess  time.Time            `json:"last_success,omitzero"`
	Failures     int                  `json:"failures,omitempty"`
	FailingSince time.Time            `json:"failing_since,omitzero"`
	LastError    string               `json:"last_error,omitempty"`
	Seen         map[string]time.Time `json:"seen"`    // id -> last time it was in the source
	Pending      []source.Item        `json:"pending"` // new, not yet marked seen
	Dropped      int                  `json:"dropped,omitempty"`
	// What the last successful fetch returned and what the filter left:
	// tells "the query finds nothing" from "nothing new".
	LastFetched     int `json:"last_fetched"`
	LastAfterFilter int `json:"last_after_filter"`
}

// State is the whole file.
type State struct {
	Version int                    `json:"version"`
	Sources map[string]*Source     `json:"sources"`
	Hosts   map[string][]time.Time `json:"hosts"` // request times within the last day
	// LastReport is when the last scheduled report went out.
	LastReport time.Time `json:"last_report,omitzero"`
}

func empty() *State {
	return &State{Version: 1, Sources: map[string]*Source{}, Hosts: map[string][]time.Time{}}
}

// Load reads the state; a missing file is an empty state.
func Load(path string) (*State, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return empty(), nil
	}
	if err != nil {
		return nil, err
	}
	st := empty()
	if err := json.Unmarshal(data, st); err != nil {
		return nil, fmt.Errorf("stav %s je poškozený (%v); smažte ho, radar začne znovu bez zahlcení starými položkami", path, err)
	}
	if st.Sources == nil {
		st.Sources = map[string]*Source{}
	}
	if st.Hosts == nil {
		st.Hosts = map[string][]time.Time{}
	}
	for _, s := range st.Sources {
		if s.Seen == nil {
			s.Seen = map[string]time.Time{}
		}
	}
	return st, nil
}

// Save writes the state atomically (temp file and rename).
func (st *State) Save(path string) error {
	data, err := json.MarshalIndent(st, "", " ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Source returns the state of a source, created when missing.
func (st *State) Source(id string) *Source {
	s := st.Sources[id]
	if s == nil {
		s = &Source{Seen: map[string]time.Time{}}
		st.Sources[id] = s
	}
	return s
}

// Prune drops sources that are not in the config any more and old request
// times. keep is the set of configured source ids.
func (st *State) Prune(keep map[string]bool, now time.Time) {
	for id := range st.Sources {
		if !keep[id] {
			delete(st.Sources, id)
		}
	}
	for h, ts := range st.Hosts {
		var kept []time.Time
		for _, t := range ts {
			if now.Sub(t) < HostWindow {
				kept = append(kept, t)
			}
		}
		if len(kept) == 0 {
			delete(st.Hosts, h)
		} else {
			st.Hosts[h] = kept
		}
	}
}

// Forget drops seen ids that have not been in the source for longer than
// the retention. Pending items stay until they are marked seen.
func (s *Source) Forget(now time.Time, retention time.Duration) {
	for id, t := range s.Seen {
		if now.Sub(t) > retention {
			delete(s.Seen, id)
		}
	}
}

// Lock is an exclusive lock on the state file across processes (two
// Claude conversations may run the server at once). It is a lock file
// created with O_EXCL, which works the same on Windows and macOS.
type Lock struct{ path string }

// staleLock is how old a lock may get before another process takes it
// over (a crashed server never removes its lock).
const staleLock = 10 * time.Minute

// Acquire waits up to wait for the lock.
func Acquire(statePath string, wait time.Duration) (*Lock, error) {
	p := statePath + ".lock"
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(wait)
	for {
		f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			f.WriteString(strconv.Itoa(os.Getpid()))
			f.Close()
			return &Lock{path: p}, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		if fi, err := os.Stat(p); err == nil && time.Since(fi.ModTime()) > staleLock {
			os.Remove(p)
			continue
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("radar právě pracuje v jiné konverzaci, zkuste to za chvíli")
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// Release removes the lock.
func (l *Lock) Release() { os.Remove(l.path) }
