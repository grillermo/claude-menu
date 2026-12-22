package main

import (
	"testing"
	"time"
)

// agy's row arrives with the Claude accounts' and competes with them.
func TestAgyRowCompetes(t *testing.T) {
	now := time.Unix(1000, 0)
	usage, ok := parseShare([]byte(`{"fetched_at":1000,"accounts":[
 {"account_email":"a@x","source":"claude","five_hour_usage":20,"weekly_usage":70},
 {"account_email":"agy","source":"agy","five_hour_usage":5.5,"weekly_usage":60},
 {"account_email":"b@x","source":"claude","five_hour_usage":0,"weekly_usage":100}]}`), now)
	if !ok {
		t.Fatal("share not usable")
	}
	if got := best(buildAccounts([]string{"a@x", "b@x", agyKey}, usage, nil)); got != agyKey {
		t.Errorf("best = %q, want agy", got)
	}
	// Without its row (the server can't read agy) it is never auto-picked.
	delete(usage, agyKey)
	if got := best(buildAccounts([]string{"a@x", "b@x", agyKey}, usage, nil)); got != "a@x" {
		t.Errorf("best = %q, want a@x", got)
	}
}
