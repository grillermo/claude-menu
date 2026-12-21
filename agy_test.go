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
	row, ok := parseAgyUsage([]byte(agySample))
	if !ok || math.Abs(*row.Five-30) > 0.01 || math.Abs(*row.Weekly-64) > 0.01 {
		t.Fatalf("got %+v ok=%v, want 30/64 used", row, ok)
	}
}

func TestParseAgyUsageUnknown(t *testing.T) {
	for _, body := range []string{"", "not json", "{}",
		`{"command":{"data":{"groups":[{"buckets":[{"id":"gemini-5h","remaining_fraction":1},{"id":"gemini-weekly"}]}]}}}`} {
		if _, ok := parseAgyUsage([]byte(body)); ok {
			t.Errorf("parseAgyUsage(%q) ok, want unknown", body)
		}
	}
}

func TestLoadAgyUsageCachesAndExpires(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "agy")
	script := "#!/bin/sh\ncat <<'EOF'\n" + agySample + "\nEOF\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	cache := filepath.Join(dir, "cache", "agy.json")
	if row := loadAgyUsage(cache, time.Now()); row.Five == nil {
		t.Fatal("no usage from the command")
	}
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if row := loadAgyUsage(cache, time.Now()); row.Five == nil {
		t.Error("fresh cache not used")
	}
	if row := loadAgyUsage(cache, time.Now().Add(maxAgyUsageAge+time.Minute)); row.Five != nil {
		t.Error("stale cache used")
	}
}
