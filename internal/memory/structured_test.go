package memory

import (
	"fmt"
	"strings"
	"testing"
)

func TestChecklistPages(t *testing.T) {
	s, _, r := fixture(t)
	for i := 1; i <= 12; i++ {
		confirm(t, s, r, fmt.Sprintf("add item release todo task%d", i))
	}
	confirm(t, s, r, "edit 1 release done task1")
	confirm(t, s, r, "add item other todo unrelated")
	got := ask(t, s, r, "items release todo")
	if !strings.Contains(got, "11/12") || !strings.Contains(got, "todo 11") || strings.Contains(got, "unrelated") {
		t.Fatal(got)
	}
	next := ask(t, s, r, "items release todo 11")
	if !strings.Contains(next, "task12") || strings.Contains(next, "task11") {
		t.Fatal(next)
	}
	if got := ask(t, s, r, "find task"); got != unavailable {
		t.Fatal(got)
	}
}
func TestSnapshot(t *testing.T) {
	s, _, r := fixture(t)
	for _, bad := range []string{"latency ms 2026-02-29 5", "latency ms 2026-12-25 NaN"} {
		if got := ask(t, s, r, "add data "+bad); got != usage {
			t.Fatal(got)
		}
	}
	confirm(t, s, r, "add data latency ms 2026-12-25 1.50")
	confirm(t, s, r, "add data latency s 2026-12-25 2")
	confirm(t, s, r, "add data latency ms 2026-12-24 3")
	q := "data latency ms 2026-12-25"
	if got := ask(t, s, r, q); !strings.Contains(got, "1.50") || strings.Contains(got, "#2") || strings.Contains(got, "#3") {
		t.Fatal(got)
	}
	confirm(t, s, r, "add data latency ms 2026-12-25 7")
	if got := ask(t, s, r, q); !strings.Contains(got, "核对") {
		t.Fatal(got)
	}
}
