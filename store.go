package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/sreenivas-sadhu-prabhakara/carrier-compliance-dispatch-gate/internal/carrier"
)

// Store keeps the register in memory and on disk in one plain JSON file, and
// the uploaded documents in a folder beside it named after the file plus
// ".files". Writes go to a temporary file that is then renamed over the old
// one, so a crash leaves the previous good file intact. Memory changes only
// after the file has been saved.
type Store struct {
	mu       sync.RWMutex
	path     string
	register *carrier.Register
}

func OpenStore(path string) (*Store, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("data file %s: %w", path, err)
	}
	s := &Store{path: absolute, register: carrier.New()}

	raw, err := os.ReadFile(absolute)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("could not read the data file %s: %w", absolute, err)
	}
	if len(raw) == 0 {
		// An empty file is a cut-off one, not a new register. Opening it as new would hide the loss.
		return nil, fmt.Errorf("the data file %s is empty: put your backup copy in its place, or delete the file to start a new register", absolute)
	}
	loaded := carrier.New()
	if err := json.Unmarshal(raw, loaded); err != nil {
		return nil, fmt.Errorf("the data file %s is not valid JSON (it may be cut off): put your backup copy in its place: %w", absolute, err)
	}
	loaded.Normalise()
	s.register = loaded
	return s, nil
}

func (s *Store) Path() string     { return s.path }
func (s *Store) FilesDir() string { return s.path + ".files" }

// Read runs fn against the register under a read lock.
func (s *Store) Read(fn func(r *carrier.Register)) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	fn(s.register)
}

// Write runs fn against a copy of the register, saves the copy, and only then
// makes it the register. If fn or the save fails, nothing has changed.
func (s *Store) Write(fn func(r *carrier.Register) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := json.Marshal(s.register)
	if err != nil {
		return fmt.Errorf("could not copy the register: %w", err)
	}
	next := carrier.New()
	if err := json.Unmarshal(raw, next); err != nil {
		return fmt.Errorf("could not copy the register: %w", err)
	}
	next.Normalise()
	if err := fn(next); err != nil {
		return err
	}
	raw, err = json.MarshalIndent(next, "", "  ")
	if err != nil {
		return fmt.Errorf("could not encode the register: %w", err)
	}
	if err := atomicWrite(s.path, append(raw, '\n')); err != nil {
		return err
	}
	s.register = next
	return nil
}

// PutFile saves an uploaded document under its SHA-256 and returns that name.
// The same file uploaded twice is stored once.
func (s *Store) PutFile(content []byte) (string, error) {
	sum := sha256.Sum256(content)
	name := hex.EncodeToString(sum[:])
	dir := s.FilesDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("could not create %s: %w", dir, err)
	}
	target := filepath.Join(dir, name)
	if _, err := os.Stat(target); err == nil {
		return name, nil
	}
	return name, atomicWrite(target, content)
}

// OpenFile reads a stored document back, and refuses one whose content no
// longer matches its name.
func (s *Store) OpenFile(sha string) ([]byte, error) {
	if len(sha) != 64 {
		return nil, errors.New("not a stored file")
	}
	raw, err := os.ReadFile(filepath.Join(s.FilesDir(), sha))
	if err != nil {
		return nil, fmt.Errorf("the stored file is missing from %s: %w", s.FilesDir(), err)
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != sha {
		return nil, fmt.Errorf("the stored file %s has been changed since it was uploaded", sha)
	}
	return raw, nil
}

func atomicWrite(path string, raw []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("could not create %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("could not write beside %s: %w", path, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // harmless once the rename has happened

	// The register holds carriers' PAN, TIN and bank details: readable by
	// the account that runs the tool and nobody else.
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
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("could not replace %s: %w", path, err)
	}
	return nil
}
