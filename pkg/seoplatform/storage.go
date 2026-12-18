package seoplatform

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
)

// Storage keeps the Registration. It holds no secret (only the platform's public key), but tampering with it
// would let someone else's key in, so keep it out of the web root.
type Storage interface {
	Load() (*Registration, error)
	Save(Registration) error
}

type memoryStorage struct {
	mu  sync.RWMutex
	reg *Registration
}

func MemoryStorage() Storage { return &memoryStorage{} }

func (m *memoryStorage) Load() (*Registration, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.reg == nil {
		return nil, nil
	}
	r := *m.reg
	return &r, nil
}

func (m *memoryStorage) Save(r Registration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reg = &r
	return nil
}

type fileStorage struct{ path string }

// FileStorage keeps the registration in a JSON file (mode 0600, written atomically).
func FileStorage(path string) Storage { return fileStorage{path: path} }

func (f fileStorage) Load() (*Registration, error) {
	b, err := os.ReadFile(f.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var r Registration
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

func (f fileStorage) Save(r Registration) error {
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(f.path), ".seo-platform-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), f.path)
}
