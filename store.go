package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/sreenivas-sadhu-prabhakara/hamali-loading-gang-tally-wage-register/internal/hamali"
)

// Store keeps the register in memory and on disk in one plain JSON file.
//
// Writes go to a temporary file in the same directory, are flushed, and are
// then renamed over the old one, so a crash or a full disk leaves the previous
// good file intact. Memory changes only after the file is saved.
type Store struct {
	mu   sync.RWMutex
	path string
	book *hamali.Book
}

// OpenStore loads the data file, or starts an empty register if there is none.
// An empty, cut-off or unreadable file is refused, never opened as empty.
func OpenStore(path string) (*Store, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("data file %s: %w", path, err)
	}
	s := &Store{path: absolute, book: &hamali.Book{}}
	raw, err := os.ReadFile(absolute)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("could not read the data file %s: %w", absolute, err)
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("the data file %s is empty: put your backup copy in its place, or move the file away to start a new register", absolute)
	}
	loaded := &hamali.Book{}
	if err := json.Unmarshal(raw, loaded); err != nil {
		return nil, fmt.Errorf("the data file %s is not valid JSON (it may have been cut off): %w; put your backup copy in its place", absolute, err)
	}
	if loaded.Entries == nil {
		return nil, fmt.Errorf("the data file %s holds no register; put your backup copy in its place, or move the file away to start a new register", absolute)
	}
	s.book = loaded
	return s, nil
}

// Path is where the data file lives.
func (s *Store) Path() string { return s.path }

// Read runs fn against the register under a read lock.
func (s *Store) Read(fn func(b *hamali.Book)) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	fn(s.book)
}

// Write runs fn against a copy of the register, saves the copy, and only then
// makes it the register. If fn or the save fails, nothing has changed.
func (s *Store) Write(fn func(b *hamali.Book) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := &hamali.Book{Entries: append([]hamali.Entry(nil), s.book.Entries...)}
	if err := fn(next); err != nil {
		return err
	}
	if err := s.save(next); err != nil {
		return err
	}
	s.book = next
	return nil
}

func (s *Store) save(book *hamali.Book) error {
	raw, err := json.MarshalIndent(book, "", "  ")
	if err != nil {
		return fmt.Errorf("could not encode the register: %w", err)
	}
	raw = append(raw, '\n')
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("could not create %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(s.path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("could not write beside %s: %w", s.path, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // harmless once the rename has happened
	// Wages and names of workers: readable by the owner of the file and nobody else.
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("could not set permissions on %s: %w", tmpName, err)
	}
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return fmt.Errorf("could not write %s: %w", tmpName, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("could not flush %s: %w", tmpName, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("could not close %s: %w", tmpName, err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return fmt.Errorf("could not replace %s: %w", s.path, err)
	}
	return nil
}
