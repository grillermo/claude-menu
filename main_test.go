package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func f(v float64) *float64 { return &v }

func TestPct(t *testing.T) {
	cases := []struct {
		in   *float64
		want string
	}{
		{nil, "--"},
		{f(0), "0%"},
		{f(6), "6%"},
		{f(99.9), "99%"}, // floor
		{f(100), "100%"},
	}
	for _, c := range cases {
		if got := pct(c.in); got != c.want {
			t.Errorf("pct(%v) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestMaxed(t *testing.T) {
	cases := []struct {
		a    account
		want bool
	}{
		{account{Five: f(50), Weekly: f(50)}, false},
		{account{Five: f(100), Weekly: f(10)}, true},
		{account{Five: f(10), Weekly: f(100)}, true},
		{account{Five: nil, Weekly: nil}, false}, // unknown is not maxed
		{account{Five: f(100)}, true},
	}
	for i, c := range cases {
		if got := c.a.maxed(); got != c.want {
			t.Errorf("case %d: maxed() = %v, want %v", i, got, c.want)
		}
	}
}

func TestBest(t *testing.T) {
	accts := []account{
		{Email: "a", Five: f(28), Weekly: f(41)},
		{Email: "b", Five: f(8), Weekly: f(40)},                // most headroom in both → winner
		{Email: "c", Five: f(0), Weekly: f(0), Disabled: true}, // skipped: disabled
	}
	if got := best(accts); got != "b" {
		t.Errorf("best() = %q, want b", got)
	}

	// Same 5h: lowest 7d wins.
	tie := []account{
		{Email: "x", Five: f(10), Weekly: f(60)},
		{Email: "y", Five: f(10), Weekly: f(30)},
	}
	if got := best(tie); got != "y" {
		t.Errorf("best(tie) = %q, want y", got)
	}

	// Maxed (either window) and unknown-usage accounts don't qualify.
	none := []account{
		{Email: "m", Five: f(100), Weekly: f(10)},
		{Email: "w", Five: f(0), Weekly: f(100)},
		{Email: "u", Five: nil, Weekly: nil},
	}
	if got := best(none); got != "" {
		t.Errorf("best(none) = %q, want empty", got)
	}
}

func at(s string) *time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return &t
}

// Weekly headroom outweighs a slightly lower 5h, so the accounts drain evenly
// (the live numbers that motivated the formula).
func TestBestPrefersUnspentWeek(t *testing.T) {
	now := *at("2026-12-22T20:00:00Z")
	accts := []account{
		{Email: "g", Five: f(23), Weekly: f(88), WeeklyResetAt: at("2026-12-24T19:00:00Z")},
		{Email: "h", Five: f(23), Weekly: f(81), WeeklyResetAt: at("2026-12-24T17:00:00Z")},
		{Email: "c", Five: f(25), Weekly: f(10), WeeklyResetAt: at("2026-12-24T20:00:00Z")},
		{Email: "agy", Five: f(25.74), Weekly: f(100), WeeklyResetAt: at("2026-12-25T18:23:43Z")},
	}
	if got := bestAt(accts, now); got != "c" {
		t.Errorf("bestAt = %q, want c", got)
	}
}

// With equal usage, the week that resets sooner has more to spend per hour.
func TestBestPrefersSoonerWeeklyReset(t *testing.T) {
	now := *at("2026-12-22T00:00:00Z")
	accts := []account{
		{Email: "late", Five: f(10), Weekly: f(50), WeeklyResetAt: at("2026-12-28T00:00:00Z")},
		{Email: "soon", Five: f(10), Weekly: f(50), WeeklyResetAt: at("2026-12-23T00:00:00Z")},
	}
	if got := bestAt(accts, now); got != "soon" {
		t.Errorf("bestAt = %q, want soon", got)
	}
}

// An account near its 5h cap yields even with more weekly left.
func TestBestWeighsFiveHour(t *testing.T) {
	now := *at("2026-12-22T00:00:00Z")
	reset := at("2026-12-25T00:00:00Z")
	accts := []account{
		{Email: "capped", Five: f(95), Weekly: f(20), WeeklyResetAt: reset},
		{Email: "free", Five: f(5), Weekly: f(40), WeeklyResetAt: reset},
	}
	if got := bestAt(accts, now); got != "free" {
		t.Errorf("bestAt = %q, want free", got)
	}
}

func TestFallbackSkipsMaxed(t *testing.T) {
	enabled := []account{
		{Email: "w", Five: f(0), Weekly: f(100)},
		{Email: "u"},
	}
	if got := fallback(enabled); got != "u" {
		t.Errorf("fallback = %q, want u", got)
	}
	if got := fallback(enabled[:1]); got != "w" {
		t.Errorf("fallback(all maxed) = %q, want w", got)
	}
}

func TestWeeklyResetParsing(t *testing.T) {
	good, bad := "2026-12-25T18:23:43Z", "soon"
	if r := (usageRow{WeeklyResetsAt: &good}).weeklyReset(); r == nil || !r.Equal(*at(good)) {
		t.Errorf("weeklyReset(good) = %v", r)
	}
	if r := (usageRow{WeeklyResetsAt: &bad}).weeklyReset(); r != nil {
		t.Errorf("weeklyReset(bad) = %v, want nil", r)
	}
	if r := (usageRow{}).weeklyReset(); r != nil {
		t.Errorf("weeklyReset(nil) = %v, want nil", r)
	}
}

func TestMenuRowsSectionsAndOrder(t *testing.T) {
	accts := []account{
		{Email: "a", Five: f(28), Weekly: f(41)},
		{Email: "b", Five: f(8), Weekly: f(40)}, // most headroom → floated first
		{Email: "d", Disabled: true},
	}
	rows := menuRows(accts)
	if len(rows) != 3 {
		t.Fatalf("got %d rows, want 3", len(rows))
	}
	if rows[0].Key != "b" {
		t.Errorf("row[0] = %q, want b (floated to top)", rows[0].Key)
	}
	if rows[0].Section != "Accounts" || rows[2].Section != "Disabled" {
		t.Errorf("sections = %q/%q, want Accounts/Disabled", rows[0].Section, rows[2].Section)
	}
	if rows[2].Key != "d" {
		t.Errorf("disabled row = %q, want d", rows[2].Key)
	}
}

func TestMenuRowsSingleSectionWhenNoneDisabled(t *testing.T) {
	rows := menuRows([]account{
		{Email: "a", Five: f(10), Weekly: f(10)},
		{Email: "b", Five: f(20), Weekly: f(20)},
	})
	for _, r := range rows {
		if r.Section != "Accounts" {
			t.Errorf("section = %q, want all Accounts (so chicle draws no heading)", r.Section)
		}
	}
}

func TestDisabledRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "disabled")

	// Missing file reads as empty.
	if got := readDisabled(path); len(got) != 0 {
		t.Errorf("readDisabled(missing) = %v, want empty", got)
	}

	set := map[string]bool{"hola@grillermo.com": true, "x@y.com": true}
	if err := writeDisabled(path, set); err != nil {
		t.Fatalf("writeDisabled: %v", err)
	}
	got := readDisabled(path)
	if !reflect.DeepEqual(got, set) {
		t.Errorf("round trip = %v, want %v", got, set)
	}

	// Enabling the last one leaves an empty (but valid) set.
	if err := writeDisabled(path, map[string]bool{}); err != nil {
		t.Fatalf("writeDisabled(empty): %v", err)
	}
	if got := readDisabled(path); len(got) != 0 {
		t.Errorf("readDisabled after clearing = %v, want empty", got)
	}
}

func TestBuildAccounts(t *testing.T) {
	live := []string{"a", "b", "c"}
	usage := map[string]usageRow{
		"a": {Email: "a", Five: f(5), Weekly: f(10)},
		"c": {Email: "c", Five: f(50), Weekly: f(60)},
	}
	disabled := map[string]bool{"b": true}

	accts := buildAccounts(live, usage, disabled)
	if len(accts) != 3 {
		t.Fatalf("got %d accounts, want 3", len(accts))
	}
	if accts[0].Five == nil || *accts[0].Five != 5 {
		t.Errorf("a.Five = %v, want 5", accts[0].Five)
	}
	if !accts[1].Disabled {
		t.Errorf("b should be disabled")
	}
	if accts[1].Five != nil {
		t.Errorf("b has no usage, want nil Five")
	}
}

func TestSequenceEmails(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sequence.json")
	os.WriteFile(path, []byte(`{"activeAccountNumber": 4, "sequence": [3, 2, 4],
		"accounts": {"2": {"email": "b@x"}, "3": {"email": "a@x"}, "4": {"email": "c@x"}}}`), 0o644)
	got, err := sequenceEmails(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"a@x", "b@x", "c@x"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	// A sequence entry with no account is a shape we don't understand: error,
	// so the caller falls back to `cswap list --json`.
	os.WriteFile(path, []byte(`{"sequence": [1], "accounts": {}}`), 0o644)
	if _, err := sequenceEmails(path); err == nil {
		t.Fatal("want an error for a dangling sequence entry")
	}
	if _, err := sequenceEmails(filepath.Join(dir, "missing.json")); err == nil {
		t.Fatal("want an error for a missing file")
	}
}

func TestSoleAccount(t *testing.T) {
	one := buildAccounts([]string{"a@x"}, nil, map[string]bool{})
	if got := soleAccount(one); got != "a@x" {
		t.Errorf("one enabled account: got %q, want a@x", got)
	}
	oneOff := buildAccounts([]string{"a@x"}, nil, map[string]bool{"a@x": true})
	if got := soleAccount(oneOff); got != "" {
		t.Errorf("one disabled account: got %q, want picker (\"\")", got)
	}
	two := buildAccounts([]string{"a@x", "b@x"}, nil, map[string]bool{"b@x": true})
	if got := soleAccount(two); got != "" {
		t.Errorf("two accounts: got %q, want picker (\"\")", got)
	}
}
