// Package store provides an atomic JSON development adapter. It is not a replacement
// for PostgreSQL transactions in a multi-instance deployment.
package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

type Store[T any] struct {
	mu    sync.Mutex
	path  string
	value T
}

func Open[T any](path string, initial T) (*Store[T], error) {
	s := &Store[T]{path: path, value: initial}
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(b, &s.value); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store[T]) View(fn func(T) error) error { s.mu.Lock(); defer s.mu.Unlock(); return fn(s.value) }

// Update clones state and commits only after the new durable file is written.
// A handler error or disk error therefore cannot leave an in-memory half-write.
func (s *Store[T]) Update(fn func(*T) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := json.Marshal(s.value)
	if err != nil {
		return err
	}
	var next T
	if err = json.Unmarshal(b, &next); err != nil {
		return err
	}
	if err = fn(&next); err != nil {
		return err
	}
	b, err = json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	if s.path != "" {
		if err = os.MkdirAll(filepath.Dir(s.path), 0700); err != nil {
			return err
		}
		f, err := os.CreateTemp(filepath.Dir(s.path), ".careerlab-*.tmp")
		if err != nil {
			return err
		}
		name := f.Name()
		defer os.Remove(name)
		if err = f.Chmod(0600); err != nil {
			f.Close()
			return err
		}
		if _, err = f.Write(b); err != nil {
			f.Close()
			return err
		}
		if err = f.Sync(); err != nil {
			f.Close()
			return err
		}
		if err = f.Close(); err != nil {
			return err
		}
		if err = os.Rename(name, s.path); err != nil {
			return err
		}
	}
	s.value = next
	return nil
}
