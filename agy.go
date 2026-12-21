package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// agyKey stands in for an account email in the picker, the disabled file and
// stdout: the shell wrapper launches agy (the Antigravity CLI) when it reads it.
const agyKey = "agy"

const (
	// `agy usage` takes about two seconds, so its answer is reused for a while.
	maxAgyUsageAge  = 5 * time.Minute
	agyUsageTimeout = 5 * time.Second
)

// loadAgyUsage returns agy's Gemini quota, the one its default model draws on.
// Unknown usage comes back as nil figures, which --auto never picks.
func loadAgyUsage(cachePath string, now time.Time) usageRow {
	if cachePath != "" {
		if st, err := os.Stat(cachePath); err == nil && now.Sub(st.ModTime()) < maxAgyUsageAge {
			if body, err := os.ReadFile(cachePath); err == nil {
				if row, ok := parseAgyUsage(body); ok {
					return row
				}
			}
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), agyUsageTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "agy", "usage", "--json")
	cmd.WaitDelay = 500 * time.Millisecond
	body, err := cmd.Output()
	if err != nil {
		return usageRow{Email: agyKey}
	}
	row, ok := parseAgyUsage(body)
	if ok && cachePath != "" {
		// Best effort: without a cache the next launch just asks again.
		if os.MkdirAll(filepath.Dir(cachePath), 0o755) == nil {
			_ = os.WriteFile(cachePath, body, 0o600)
		}
	}
	return row
}

// parseAgyUsage reads `agy usage --json`, which reports the fraction left in
// each window, into percent used. ok is false unless both windows are there.
func parseAgyUsage(body []byte) (usageRow, bool) {
	row := usageRow{Email: agyKey}
	var out struct {
		Command struct {
			Data struct {
				Groups []struct {
					Buckets []struct {
						ID        string   `json:"id"`
						Remaining *float64 `json:"remaining_fraction"`
					} `json:"buckets"`
				} `json:"groups"`
			} `json:"data"`
		} `json:"command"`
	}
	if json.Unmarshal(body, &out) != nil {
		return row, false
	}
	for _, g := range out.Command.Data.Groups {
		for _, b := range g.Buckets {
			if b.Remaining == nil {
				continue
			}
			used := (1 - *b.Remaining) * 100
			switch b.ID {
			case "gemini-5h":
				row.Five = &used
			case "gemini-weekly":
				row.Weekly = &used
			}
		}
	}
	return row, row.Five != nil && row.Weekly != nil
}

func agyCachePath() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "claude-menu", "agy-usage.json")
}
