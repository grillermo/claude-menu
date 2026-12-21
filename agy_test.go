package main

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const agySample = `{"command":{"data":{"groups":[
 {"buckets":[{"id":"gemini-weekly","remaining_fraction":0.36},{"id":"gemini-5h","remaining_fraction":0.7}]},
 {"buckets":[{"id":"3p-weekly","remaining_fraction":1},{"id":"3p-5h","remaining_fraction":1}]}]}}}`

func TestParseAgyUsageReadsGeminiAsUsed(t *testing.T) {
	row, ok := parseAgyUsage([]byte(agySample), time.Now())
	if !ok || math.Abs(*row.Five-30) > 0.01 || math.Abs(*row.Weekly-64) > 0.01 {
		t.Fatalf("got %+v ok=%v, want 30/64 used", row, ok)
	}
}

func TestParseAgyUsageUnknown(t *testing.T) {
	for _, body := range []string{"", "not json", "{}",
		`{"command":{"data":{"groups":[{"buckets":[{"id":"gemini-5h","remaining_fraction":1},{"id":"gemini-weekly"}]}]}}}`} {
		if _, ok := parseAgyUsage([]byte(body), time.Now()); ok {
			t.Errorf("parseAgyUsage(%q) ok, want unknown", body)
		}
	}
}

func TestParseAgyUsageWindowReset(t *testing.T) {
	body := []byte(`{"command":{"data":{"groups":[{"buckets":[
 {"id":"gemini-5h","remaining_fraction":0.1,"reset_time":"2026-12-21T17:00:00Z"},
 {"id":"gemini-weekly","remaining_fraction":0.4,"reset_time":"2026-12-25T17:00:00Z"}]}]}}}`)
	row, ok := parseAgyUsage(body, time.Date(2026, 12, 21, 18, 0, 0, 0, time.UTC))
	if !ok || *row.Five != 0 || math.Abs(*row.Weekly-60) > 0.01 {
		t.Fatalf("got %+v ok=%v, want 0/60 used", row, ok)
	}
}

func TestRefreshThenLoadAgyUsage(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "agy")
	script := "#!/bin/sh\ncat <<'EOF'\n" + agySample + "\nEOF\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	cache := filepath.Join(dir, "cache", "agy.json")

	check := func(name string, now time.Time, wantKnown, wantRefresh bool) {
		t.Helper()
		refreshed := false
		row := loadAgyUsage(cache, now, func() { refreshed = true })
		if (row.Five != nil) != wantKnown || refreshed != wantRefresh {
			t.Errorf("%s: known=%v refreshed=%v, want %v %v", name, row.Five != nil, refreshed, wantKnown, wantRefresh)
		}
	}
	check("missing", time.Now(), false, true)
	if err := refreshAgyUsage(cache); err != nil {
		t.Fatal(err)
	}
	check("fresh", time.Now(), true, false)
	check("old", time.Now().Add(time.Hour), true, true)
	check("too old", time.Now().Add(maxAgyUsageAge+time.Hour), false, true)

	// A failed refresh keeps the last answer.
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if refreshAgyUsage(cache) == nil {
		t.Error("failing agy reported no error")
	}
	check("after failure", time.Now(), true, false)
}
