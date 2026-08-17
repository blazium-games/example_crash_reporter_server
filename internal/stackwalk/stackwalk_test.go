package stackwalk

import "testing"

func TestParseAnalysis(t *testing.T) {
	text := "Operating system: Windows\nCrash reason: EXCEPTION_ACCESS_VIOLATION_READ\nCrash address: 0x0\nThread 0 (crashed)\n 0  foo + 0x10\n"
	res := ParseAnalysis(text)
	if !res.OK || res.CrashReason != "EXCEPTION_ACCESS_VIOLATION_READ" || res.CrashAddress != "0x0" {
		t.Fatalf("%+v", res)
	}
	if res.ThreadHint == "" {
		t.Fatal("expected crashed thread hint")
	}
}

func TestDefaultBinNonEmpty(t *testing.T) {
	bin := DefaultBin()
	if bin == "" {
		t.Fatal("DefaultBin returned empty")
	}
}
