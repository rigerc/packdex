package secrets

import (
	"context"
	"errors"
	"runtime"
	"testing"
	"time"

	"github.com/zalando/go-keyring"
)

// fake is a Keyring over a map instead of the system.
func fake(t *testing.T) *Keyring {
	t.Helper()
	values := map[string]string{}
	return &Keyring{
		available: func() bool { return true },
		get: func(service, user string) (string, error) {
			value, ok := values[service+"/"+user]
			if !ok {
				return "", keyring.ErrNotFound
			}
			return value, nil
		},
		set: func(service, user, value string) error { values[service+"/"+user] = value; return nil },
		remove: func(service, user string) error {
			if _, ok := values[service+"/"+user]; !ok {
				return keyring.ErrNotFound
			}
			delete(values, service+"/"+user)
			return nil
		},
		timeout: time.Minute,
	}
}

func TestStores(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, store := range map[string]Store{"keyring": fake(t), "memory": &Memory{}} {
		t.Run(name, func(t *testing.T) {
			if _, err := store.Get(ctx, "a"); !errors.Is(err, ErrNotFound) {
				t.Fatalf("get from an empty store: %v", err)
			}
			if err := store.Delete(ctx, "a"); !errors.Is(err, ErrNotFound) {
				t.Fatalf("delete from an empty store: %v", err)
			}
			for _, value := range []string{"one", "two"} {
				if err := store.Set(ctx, "a", value); err != nil {
					t.Fatal(err)
				}
				if got, err := store.Get(ctx, "a"); got != value || err != nil {
					t.Fatalf("got %q %v", got, err)
				}
			}
			if err := store.Delete(ctx, "a"); err != nil {
				t.Fatal(err)
			}
			if _, err := store.Get(ctx, "a"); !errors.Is(err, ErrNotFound) {
				t.Fatalf("get after delete: %v", err)
			}
		})
	}
}

func TestStoresThatFail(t *testing.T) {
	t.Parallel()
	broken := errors.New("broken")
	failing := func(err error) *Keyring {
		k := fake(t)
		k.get = func(string, string) (string, error) { return "", err }
		k.set = func(string, string, string) error { return err }
		k.remove = func(string, string) error { return err }
		return k
	}
	missing := fake(t)
	missing.available = func() bool { return false }
	for name, tt := range map[string]struct {
		store Store
		want  error
	}{
		"none":        {None{}, ErrUnavailable},
		"memory":      {&Memory{Err: broken}, broken},
		"no service":  {missing, ErrUnavailable},
		"unsupported": {failing(keyring.ErrUnsupportedPlatform), ErrUnavailable},
		"broken":      {failing(broken), broken},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			_, get := tt.store.Get(ctx, "a")
			for _, err := range []error{get, tt.store.Set(ctx, "a", "b"), tt.store.Delete(ctx, "a")} {
				if !errors.Is(err, tt.want) {
					t.Errorf("got %v, want %v", err, tt.want)
				}
			}
		})
	}
}

// A locked keyring waits for its prompt, which nobody may answer.
func TestKeyringThatHangs(t *testing.T) {
	t.Parallel()
	block := make(chan struct{})
	t.Cleanup(func() { close(block) })
	k := fake(t)
	k.get = func(string, string) (string, error) { <-block; return "", nil }
	k.timeout = time.Millisecond
	if _, err := k.Get(context.Background(), "a"); !errors.Is(err, ErrTimeout) {
		t.Errorf("no answer: %v", err)
	}
	k.timeout = time.Minute
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := k.Get(ctx, "a"); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}

// This only looks for the service; it reads nothing from the real keyring.
func TestAvailableWithoutABus(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("always available")
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path="+t.TempDir()+"/none")
	if available() {
		t.Error("available without a session bus")
	}
	if s := System(); s.get == nil || s.set == nil || s.remove == nil || s.timeout != timeout {
		t.Error("the system keyring is not wired up")
	}
}
