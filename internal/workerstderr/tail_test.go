package workerstderr

import (
	"strings"
	"testing"
)

func TestTailRetainsExactSuffix(t *testing.T) {
	var tail Tail
	if n, err := tail.Write(nil); n != 0 || err != nil || tail.String() != "" || tail.data != nil {
		t.Fatalf("empty Write = %d, %v; tail = %q", n, err, tail.String())
	}
	const first = "short diagnostic\n"
	_, _ = tail.Write([]byte(first))
	if tail.String() != first {
		t.Fatalf("short diagnostic = %q, want %q", tail.String(), first)
	}
	chunk := strings.Repeat("x", 3<<20)
	if n, err := tail.Write([]byte(chunk)); n != len(chunk) || err != nil {
		t.Fatalf("large Write = %d, %v", n, err)
	}
	const last = "\nlast diagnostic\n"
	_, _ = tail.Write([]byte(last))
	if got, want := tail.String(), chunk[:Capacity-len(last)]+last; got != want {
		t.Fatalf("retained %d bytes, want %d bytes with the trailing diagnostic", len(got), len(want))
	}
}
