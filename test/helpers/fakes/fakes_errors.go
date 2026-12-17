package fakes

import "sync"

// errBox stores injectable per-operation errors shared by the in-memory fakes.
type errBox struct {
	mu     sync.Mutex
	Errors map[string]error
}

// SetError injects an error for one operation name (nil clears it).
func (b *errBox) SetError(op string, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err == nil {
		delete(b.Errors, op)
		return
	}
	b.Errors[op] = err
}

func (b *errBox) fail(op string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.Errors[op]
}
