package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

// agyKey stands in for an account email in the picker, the disabled file and
// stdout: the shell wrapper launches agy (the Antigravity CLI) when it reads it.
const agyKey = "agy"

const (
	// `agy usage` takes about two seconds, too long to hold a launch, so a
	// launch only ever reads the last saved answer. One older than
	// agyRefreshAge also starts a background refresh for the next launch.
	agyRefreshAge = time.Minute
	// Past this the refreshes must be failing (signed out, offline): unknown.
	maxAgyUsageAge  = 24 * time.Hour
	agyUsageTimeout = 20 * time.Second
)

// loadAgyUsage returns agy's Gemini quota, the one its default model draws on,
// from the saved answer, calling refresh when that is missing or getting old.
// Unknown usage comes back as nil figures, which --auto never picks.
func loadAgyUsage(cachePath string, now time.Time, refresh func()) usageRow {
	unknown := usageRow{Email: agyKey}
	st, err := os.Stat(cachePath)
	if err != nil {
		refresh()
		return unknown
	}
	age := now.Sub(st.ModTime())
	if age > agyRefreshAge {
		refresh()
	}
	body, err := os.ReadFile(cachePath)
	if err != nil || age > maxAgyUsageAge {
		return unknown
	}
	row, ok := parseAgyUsage(body, now)
	if !ok {
		return unknown
	}
	return row
}

// startAgyRefresh runs this binary with --refresh-agy in its own session, so it
// outlives the launch. Its output goes to /dev/null: the shell wrapper reads
// our stdout and would otherwise wait for it to close.
func startAgyRefresh() {
	self, err := os.Executable()
	if err != nil {
		return
	}
	cmd := exec.Command(self, "--refresh-agy")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	_ = cmd.Start()
}

// refreshAgyUsage asks agy for its usage and saves a usable answer, replacing
// the file atomically since a launch may be reading it.
func refreshAgyUsage(cachePath string) error {
	ctx, cancel := context.WithTimeout(context.Background(), agyUsageTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "agy", "usage", "--json")
	cmd.WaitDelay = 500 * time.Millisecond
	body, err := cmd.Output()
	if err != nil {
		return err
	}
	if _, ok := parseAgyUsage(body, time.Now()); !ok {
		return errors.New("agy usage: no Gemini quota in the answer")
	}
	dir := filepath.Dir(cachePath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".agy-usage-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(body)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), cachePath)
}

// parseAgyUsage reads `agy usage --json`, which reports the fraction left in
// each window, into percent used. A window whose reset time has passed since the
// answer was saved counts as unused. ok is false unless both windows are there.
func parseAgyUsage(body []byte, now time.Time) (usageRow, bool) {
	row := usageRow{Email: agyKey}
	var out struct {
		Command struct {
			Data struct {
				Groups []struct {
					Buckets []struct {
						ID        string   `json:"id"`
						Remaining *float64 `json:"remaining_fraction"`
						Reset     string   `json:"reset_time"`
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
			if t, err := time.Parse(time.RFC3339, b.Reset); err == nil && now.After(t) {
				used = 0
			}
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
