package tokens

import (
	"strings"
	"testing"
	"time"
)

func TestCount(t *testing.T) {
	if err := Ready(); err != nil {
		t.Fatal(err)
	}
	// Known o200k_base counts.
	for s, want := range map[string]int{"hello world": 2, "": 0, "<|endoftext|>": 7} {
		if got := Count(s); got != want {
			t.Errorf("Count(%q) = %d, want %d", s, got, want)
		}
	}
}

func TestSpeed(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	s := strings.Repeat("func main() { fmt.Println(\"hello, world\", 42) }\n", 20000) // ~1 MB
	start := time.Now()
	n := Count(s)
	t.Logf("%d tokens from %d bytes in %v", n, len(s), time.Since(start))
}
