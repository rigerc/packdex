package httpx

import (
	"context"
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"
)

func TestLimiterIsSharedBetweenClients(t *testing.T) {
	t.Parallel()
	const perMinute = 3
	clock := &fakeClock{mu: sync.Mutex{}, now: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC), sleeps: nil}
	var (
		mu       sync.Mutex
		received []time.Time
	)
	server := serve(t, func(http.ResponseWriter, *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		received = append(received, clock.Now())
	})
	limiter := NewLimiter(perMinute)
	edit := func(o *Options) {
		o.Limiter, o.Sleep, o.Now = limiter, clock.Sleep, clock.Now
		// The limiter counts, whatever the client's own number says.
		o.PerMinute = 1000
	}
	first, _ := newClient(t, edit)
	second, _ := newClient(t, edit)
	clients := []*Client{first, second}
	for i := range 4 * perMinute {
		if _, err := clients[i%2].Do(context.Background(), Request{URL: server.URL}); err != nil {
			t.Fatal(err)
		}
	}
	for i := perMinute; i < len(received); i++ {
		if gap := received[i].Sub(received[i-perMinute]); gap < time.Minute {
			t.Errorf("requests %d and %d are %v apart, more than %d a minute", i-perMinute, i, gap, perMinute)
		}
	}
	if got := received[len(received)-1].Sub(received[0]); got != 3*time.Minute {
		t.Errorf("%d requests took %v, want 3m", len(received), got)
	}
}

func TestLimiterWithClientsAtOnce(t *testing.T) {
	t.Parallel()
	var (
		mu    sync.Mutex
		waits []time.Duration
	)
	now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	server := serve(t, func(http.ResponseWriter, *http.Request) {})
	limiter := NewLimiter(2)
	var group sync.WaitGroup
	for range 6 {
		client, _ := newClient(t, func(o *Options) {
			o.Limiter = limiter
			o.Now = func() time.Time { return now }
			o.Sleep = func(_ context.Context, d time.Duration) error {
				mu.Lock()
				defer mu.Unlock()
				waits = append(waits, d)
				return nil
			}
		})
		group.Go(func() {
			if _, err := client.Do(context.Background(), Request{URL: server.URL}); err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
	slices.Sort(waits)
	want := []time.Duration{time.Minute, time.Minute, 2 * time.Minute, 2 * time.Minute}
	if !slices.Equal(waits, want) {
		t.Fatalf("waits = %v, want %v", waits, want)
	}
}
