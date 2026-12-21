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

# 3. A plain launch offers agy; when the picker returns it, agy gets the prompt via -i.
printf '#!/bin/sh\n' > "$TMP_BIN/agy"; chmod +x "$TMP_BIN/agy"
agy() { print -r -- "AGY:$*"; }
fail() { print -u2 "FAIL $1"; exit 1; }
cat > "$TMP_BIN/fake-picker" <<'EOF'
#!/bin/sh
printf 'PICKER:%s\n' "$*" >&2
case "$*" in *--with-agy*) echo agy ;; *) echo test@example.com ;; esac
EOF
out=$(clauton "fix the tests" 2>"$TMP_BIN/err3")
[[ "$out" == "AGY:--new-session -i fix the tests" ]] || fail "test 3: $out"

# 4. Claude flags, subcommands, /commands, --last and --unattended stay on Claude.
for args in "--model sonnet" "--resume abc" "-p" "-e A=1" "--detached" "mcp list" "update" "/loop" "--last" "--unattended"; do
  clauto --no-tmux ${=args} >/dev/null 2>"$TMP_BIN/err4"
  ! grep -q -- --with-agy "$TMP_BIN/err4" || fail "test 4 offered agy for: $args"
done

# 5. --auto returns to the session already running here, without asking the picker for agy.
slug=$(cd "$REPO_DIR" && _claude_session_slug)
cd "$REPO_DIR"
cat > "$TMP_BIN/tmux" <<'EOF'
#!/bin/sh
if [ "$1" = "has-session" ]; then [ "$3" = "=$LIVE_SESSION" ]; exit; fi
printf 'TMUX:%s\n' "$*"
EOF
export LIVE_SESSION="agy-$slug"
out=$(clauto 2>"$TMP_BIN/err5")
[[ "$out" == "AGY:" && ! -s "$TMP_BIN/err5" ]] || fail "test 5 agy session: $out"
export LIVE_SESSION="claude-$slug"
out=$(clauto 2>"$TMP_BIN/err5")
[[ "$out" == "TMUX:attach -t =claude-$slug" ]] || fail "test 5 claude session: $out"

print "PASS"
