package blobstore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
	"time"
)

// Memory is an in-process object store for tests. It implements Store plus the
// upload and download signers; the "signed URLs" it returns are mem:// addresses
// that PutURL and FetchURL understand, which stand in for the browser's direct
// PUT to and GET from S3. It is safe for concurrent use.
type Memory struct {
	mu         sync.Mutex
	objects    map[string][]byte
	contentTyp map[string]string
	failDelete bool
	failPut    bool
	deleted    []string
}

// NewMemory returns an empty store.
func NewMemory() *Memory {
	return &Memory{objects: map[string][]byte{}, contentTyp: map[string]string{}}
}

func (m *Memory) Put(_ context.Context, key string, r io.ReadSeeker, _ int64, contentType string) error {
	data, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failPut {
		return errors.New("S3 unavailable")
	}
	m.objects[key], m.contentTyp[key] = data, contentType
	return nil
}

func (m *Memory) Get(_ context.Context, key string) (io.ReadCloser, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.objects[key]
	if !ok {
		return nil, ErrNotFound
	}
	return io.NopCloser(bytes.NewReader(b)), nil
}

func (m *Memory) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failDelete {
		return errors.New("S3 unavailable")
	}
	delete(m.objects, key)
	delete(m.contentTyp, key)
	m.deleted = append(m.deleted, key)
	return nil
}

func (m *Memory) Check(context.Context) error { return nil }

func (m *Memory) SignUpload(_ context.Context, key string, _ int64, mime string, _ time.Duration) (string, map[string]string, error) {
	return "mem://put/" + key, map[string]string{"Content-Type": mime}, nil
}

func (m *Memory) SignDownload(_ context.Context, key string, _ time.Duration) (string, error) {
	return "mem://get/" + key, nil
}

// FailDelete makes every Delete fail until cleared; FailPut does the same for Put.
func (m *Memory) FailDelete(on bool) { m.mu.Lock(); m.failDelete = on; m.mu.Unlock() }
func (m *Memory) FailPut(on bool)    { m.mu.Lock(); m.failPut = on; m.mu.Unlock() }

// Has reports whether key exists; Keys lists every key, sorted; Deleted lists the
// keys successfully deleted so far, in order.
func (m *Memory) Has(key string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.objects[key]
	return ok
}

func (m *Memory) Keys() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	keys := make([]string, 0, len(m.objects))
	for k := range m.objects {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func (m *Memory) Deleted() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.deleted...)
}

// Object returns a copy of the bytes and content type stored at key.
func (m *Memory) Object(key string) ([]byte, string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.objects[key]
	return append([]byte(nil), b...), m.contentTyp[key], ok
}

// PutURL performs the browser's PUT against a mem://put/ address.
func (m *Memory) PutURL(url string, data []byte, contentType string) error {
	key, ok := strings.CutPrefix(url, "mem://put/")
	if !ok {
		return fmt.Errorf("not an upload address: %q", url)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.objects[key], m.contentTyp[key] = append([]byte(nil), data...), contentType
	return nil
}

// FetchURL performs the browser's GET against a mem://get/ address.
func (m *Memory) FetchURL(url string) ([]byte, string, error) {
	key, ok := strings.CutPrefix(url, "mem://get/")
	if !ok {
		return nil, "", fmt.Errorf("not a download address: %q", url)
	}
	b, ctype, found := m.Object(key)
	if !found {
		return nil, "", ErrNotFound
	}
	return b, ctype, nil
}
