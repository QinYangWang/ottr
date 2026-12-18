package workerstderr

import "sync"

const Capacity = 64 << 10

// Tail is a concurrent-safe writer retaining only the last Capacity bytes.
type Tail struct {
	mu   sync.Mutex
	data *[Capacity]byte
	next int
	size int
}

func (t *Tail) Write(p []byte) (int, error) {
	n := len(p)
	if n == 0 {
		return 0, nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.data == nil {
		t.data = new([Capacity]byte)
	}
	if n >= Capacity {
		copy(t.data[:], p[n-Capacity:])
		t.next, t.size = 0, Capacity
		return n, nil
	}
	copied := copy(t.data[t.next:], p)
	copy(t.data[:], p[copied:])
	t.next = (t.next + n) % Capacity
	t.size = min(Capacity, t.size+n)
	return n, nil
}

func (t *Tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.size == 0 {
		return ""
	}
	if t.size < Capacity {
		return string(t.data[:t.size])
	}
	return string(t.data[t.next:]) + string(t.data[:t.next])
}
