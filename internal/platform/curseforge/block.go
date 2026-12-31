package curseforge

import (
	"sync"
	"time"
)

// blockFor is how long the other clients that share a Block stay quiet.
// CurseForge does not say how long its blocks last.
const blockFor = 5 * time.Minute

// Block carries a refusal for asking too often from the Client that got it to
// the others that share it, which all use one API key. It is safe for concurrent
// use.
type Block struct {
	now func() time.Time

	mu    sync.Mutex
	until time.Time
	err   error
}

// NewBlock builds a Block that is not blocking. A nil now means time.Now.
func NewBlock(now func() time.Time) *Block {
	if now == nil {
		now = time.Now
	}
	return &Block{now: now, mu: sync.Mutex{}, until: time.Time{}, err: nil}
}

func (b *Block) refuse(err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.until, b.err = b.now().Add(blockFor), err
}

// refusal returns the error of the refusal while it blocks, else nil.
func (b *Block) refusal() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.now().Before(b.until) {
		return b.err
	}
	return nil
}
