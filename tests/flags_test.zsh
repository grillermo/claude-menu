#!/usr/bin/env zsh
set -euo pipefail

REPO_DIR="${0:A:h:h}"
TMP_BIN=$(mktemp -d)
trap 'rm -rf "$TMP_BIN"' EXIT

# Stub cswap and tmux to record their exact argv without touching real sessions.
cat > "$TMP_BIN/cswap" <<'EOF'
#!/bin/sh
printf 'CSWAP:%s\n' "$*"
EOF
cat > "$TMP_BIN/tmux" <<'EOF'
#!/bin/sh
if [ "$1" = "has-session" ]; then
  exit 1
fi
printf 'TMUX:%s\n' "$*"
EOF
chmod +x "$TMP_BIN/cswap" "$TMP_BIN/tmux"

export PATH="$TMP_BIN:$PATH"
unset TMUX TMUX_PANE
source "$REPO_DIR/claude-menu.zsh"

# Stub _claude_menu_build and claude-menu picker.
_claude_menu_build() { return 0; }
_claude_pretrust() { return 0; }
cat > "$TMP_BIN/fake-picker" <<'EOF'
#!/bin/sh
printf 'PICKER:%s\n' "$*" >&2
printf 'test@example.com\n'
EOF
chmod +x "$TMP_BIN/fake-picker"
_CLAUDE_MENU_DIR="$TMP_BIN"
ln -sf "$TMP_BIN/fake-picker" "$TMP_BIN/claude-menu"

# 1. clauto -p must NOT call tmux and must forward -p and -e env vars.
out=$(clauto --unattended -e CLAUDIO_TASK_ID=7 -p --model sonnet "hello" 2>"$TMP_BIN/err1")
[[ "$out" == *"CSWAP:run test@example.com -- --dangerously-skip-permissions -p --model sonnet hello"* ]] || {
  print -u2 "FAIL test 1 stdout: $out"
  exit 1
}
grep -q 'PICKER:--auto --unattended' "$TMP_BIN/err1" || {
  print -u2 "FAIL test 1 picker flags: $(cat "$TMP_BIN/err1")"
  exit 1
}

# 2. clauton --unattended --detached -e KEY=VAL must NOT call tmux attach, must print session name,
#    and must pass --unattended to picker even though clauton prepends --new-session.
out=$(clauton --unattended --detached -e CLAUDIO_TASK_ID=42 "do work" 2>"$TMP_BIN/err2")
[[ "$out" != *"TMUX:attach"* ]] || { print -u2 "FAIL test 2 attached: $out"; exit 1; }
[[ "$out" == *"TMUX:new-session -d -s "* ]] || { print -u2 "FAIL test 2 no new-session: $out"; exit 1; }
[[ "$out" == *"CLAUDIO_TASK_ID=42"* ]] || { print -u2 "FAIL test 2 missing env: $out"; exit 1; }
last_line="${out##*$'\n'}"
[[ "$last_line" == claude-* ]] || { print -u2 "FAIL test 2 expected session name on last line, got: $last_line"; exit 1; }
grep -q 'PICKER:--auto --unattended' "$TMP_BIN/err2" || {
  print -u2 "FAIL test 2 picker flags: $(cat "$TMP_BIN/err2")"
  exit 1
}

print "PASS"
