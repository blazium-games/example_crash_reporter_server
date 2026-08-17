package discord

import "testing"

func TestTruncate(t *testing.T) {
	if Truncate("abc", 10) != "abc" {
		t.Fatal("short string should be unchanged")
	}
	got := Truncate("abcdefghij", 7)
	if got != "abcd..." {
		t.Fatalf("got %q", got)
	}
	if Truncate("ab", 2) != "ab" {
		t.Fatal("exact length")
	}
	if Truncate("abcd", 3) != "..." && Truncate("abcd", 3) != "abc" {
		if len(Truncate("abcd", 3)) != 3 {
			t.Fatalf("max 3 got %q", Truncate("abcd", 3))
		}
	}
}
