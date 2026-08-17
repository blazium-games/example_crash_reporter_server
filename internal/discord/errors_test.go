package discord

import (
	"strings"
	"testing"
)

func TestExtractErrorText(t *testing.T) {
	log := "Godot Engine started\n" +
		"ERROR: Crash dump created at: C:/tmp/a.dmp\n" +
		"USER ERROR: e2e gdscript error: write_minidump test\n" +
		"SCRIPT ERROR: Invalid call. Nonexistent function 'nope'.\n" +
		"some info line\n" +
		"COMPILER ERROR: parse failed\n"
	got := ExtractErrorText(log)
	for _, part := range []string{
		"ERROR: Crash dump created at:",
		"USER ERROR: e2e gdscript error: write_minidump test",
		"SCRIPT ERROR: Invalid call",
		"COMPILER ERROR: parse failed",
	} {
		if !strings.Contains(got, part) {
			t.Fatalf("missing %q in %q", part, got)
		}
	}
	if ExtractErrorText("only info\n") != "" {
		t.Fatal("expected empty when no error lines")
	}
}
