// Package secrets keeps the user's credentials in the system keyring: the macOS
// Keychain, the Windows Credential Manager, or a Secret Service such as GNOME
// Keyring or KWallet. It never falls back to a file.
package secrets

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/zalando/go-keyring"
)

const (
	service = "packdex"
	// timeout leaves time to answer an unlock prompt.
	timeout = 30 * time.Second
)

// Errors of a Store. None of them holds a secret.
var (
	// ErrNotFound means that the keyring has no such secret.
	ErrNotFound = errors.New("not in the system keyring")
	// ErrUnavailable means that this system has no keyring, as on most servers.
	ErrUnavailable = errors.New("this system has no keyring")
	// ErrTimeout means that the keyring did not answer, perhaps because nobody
	// answered its unlock prompt.
	ErrTimeout = errors.New("the system keyring did not answer")
)

// Store holds secrets by name.
type Store interface {
	Get(ctx context.Context, name string) (string, error)
	Set(ctx context.Context, name, value string) error
	// Delete returns ErrNotFound when there is nothing to delete.
	Delete(ctx context.Context, name string) error
}

// None is a system without a keyring.
type None struct{}

// Get implements Store.
func (None) Get(context.Context, string) (string, error) { return "", ErrUnavailable }

// Set implements Store.
func (None) Set(context.Context, string, string) error { return ErrUnavailable }

// Delete implements Store.
func (None) Delete(context.Context, string) error { return ErrUnavailable }

// Memory is a Store for tests. The zero value is empty and ready.
type Memory struct {
	// Err, when set, is what every call fails with.
	Err error

	mu     sync.Mutex
	values map[string]string
}

// Get implements Store.
func (m *Memory) Get(_ context.Context, name string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return "", m.Err
	}
	value, ok := m.values[name]
	if !ok {
		return "", ErrNotFound
	}
	return value, nil
}

// Set implements Store.
func (m *Memory) Set(_ context.Context, name, value string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return m.Err
	}
	if m.values == nil {
		m.values = map[string]string{}
	}
	m.values[name] = value
	return nil
}

// Delete implements Store.
func (m *Memory) Delete(_ context.Context, name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return m.Err
	}
	if _, ok := m.values[name]; !ok {
		return ErrNotFound
	}
	delete(m.values, name)
	return nil
}

// Keyring is the system keyring.
type Keyring struct {
	available func() bool
	get       func(service, user string) (string, error)
	set       func(service, user, value string) error
	remove    func(service, user string) error
	timeout   time.Duration
}

// System returns the keyring of this system. Nothing is opened before the
// first call.
func System() *Keyring {
	return &Keyring{available: available, get: keyring.Get, set: keyring.Set, remove: keyring.Delete, timeout: timeout}
}

// Get implements Store.
func (k *Keyring) Get(ctx context.Context, name string) (string, error) {
	return k.call(ctx, func() (string, error) { return k.get(service, name) })
}

// Set implements Store.
func (k *Keyring) Set(ctx context.Context, name, value string) error {
	_, err := k.call(ctx, func() (string, error) { return "", k.set(service, name, value) })
	return err
}

// Delete implements Store.
func (k *Keyring) Delete(ctx context.Context, name string) error {
	_, err := k.call(ctx, func() (string, error) { return "", k.remove(service, name) })
	return err
}

// call runs fn, which cannot be cancelled and may wait for the user, until it
// ends, ctx is done or the time is up. An abandoned fn ends with the process.
func (k *Keyring) call(ctx context.Context, fn func() (string, error)) (string, error) {
	type result struct {
		value string
		err   error
	}
	ctx, cancel := context.WithTimeoutCause(ctx, k.timeout, ErrTimeout)
	defer cancel()
	done := make(chan result, 1)
	go func() {
		if !k.available() {
			done <- result{value: "", err: ErrUnavailable}
			return
		}
		value, err := fn()
		done <- result{value: value, err: err}
	}()
	select {
	case <-ctx.Done():
		return "", context.Cause(ctx)
	case r := <-done:
		switch {
		case errors.Is(r.err, keyring.ErrNotFound):
			return "", ErrNotFound
		case errors.Is(r.err, keyring.ErrUnsupportedPlatform):
			return "", ErrUnavailable
		}
		return r.value, r.err
	}
}
