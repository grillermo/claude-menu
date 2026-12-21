# Wrap `claude` to pick a cswap account via a menu before launching. The menu
# itself is a small Go program (main.go, built next to this file into
# ./claude-menu); it reads the accounts from `cswap list --json`, annotates
# them with live usage, and prints the chosen email, which _run_claude_cswap
# then launches. The claude-personal* functions below stay as direct launchers
# for a specific account, bypassing the menu.
#
# The menu shows up every time, with the account that has the most headroom
# floated to the top. `claude --auto` (alias `clauto`) skips the menu and
# launches straight as that most-headroom account (`clauton` adds
# --new-session), e.g. `clauto "fix the
# failing tests"`. `claude --last` (alias `cla`) does the same with claude's own
# --continue, resuming the newest conversation in this directory. cswap shares
# one chat history across accounts, so which account resumes it doesn't matter.
#
# agy is a candidate too, in the menu and for `clauto`, on plain launches.
#
# This file is sourced from ~/c/zsh/programs.zsh (register_fn) and depends on
# nothing else there.

# Run Claude Code under a cswap profile, inside a tmux session named after the
# directory + branch. cswap has no session-naming flag, so we own the tmux
# session ourselves and let cswap just be the command it runs.
#
# A launch reuses the session already there for this directory + branch: it
# attaches to it (any args are dropped, since that Claude is already running).
# --new-session instead gives the launch its own session, suffixing -1, -2, ...
# when the name is taken, so two Claudes can run in the same directory.
#
# --no-tmux skips the session and runs claude right here. Already being inside
# tmux ($TMUX is set) still gets its own session, created detached on the same
# server and switched to, rather than nesting one tmux in another; the pane you
# typed in stays behind at its prompt.
#
# Which of the two can reach the Keychain depends on where you are, and the
# answer flips. cswap reads each account's credential backup out of the login
# Keychain, and those items need an Aqua (GUI) security session: a process in a
# Background session gets "backup is in the macOS Keychain but it is unreadable
# right now". `tmux new-session -d` reparents the command onto the tmux *server*,
# so what matters is the session the server was started in, not this terminal's.
#
#   Sitting at the machine   terminal is Aqua. --no-tmux is the safe one; a tmux
#                            server left over from an SSH login is not.
#   Over SSH                 this terminal is Background -- verify with
#                            `launchctl managername`. --no-tmux FAILS here. Plain
#                            claude-personal works, provided the server was started
#                            from the GUI session.
#
# On the 2015 box that last condition is arranged by a LaunchAgent,
# ~/Library/LaunchAgents/com.grillermo.tmux-server.plist, which sets
# LimitLoadToSessionType=Aqua and starts a `keychain` session at login. One tmux
# server per user means every later mbpssh lands on it and inherits the access.
# Auto-login re-establishes it after a reboot with nothing typed at the machine.
#
# Cheapest check, no API call: `cswap switch <n>` from both sides and compare.
# Pre-answer Claude Code's per-folder consent dialogs for the current
# directory. Trust ("Do you trust the files in this folder?") is answered
# yes everywhere; "Allow external CLAUDE.md file imports?" is answered yes
# only under ~/c (forks there included), so repos elsewhere still ask.
# The flags live in projects["<realpath>"] inside each .claude.json
# the machine's profiles read (the default login's and every cswap profile's).
# Silent and non-fatal: if python3 or the script is missing, the launch just
# proceeds and the dialog appears once, as before.
_claude_pretrust() {
  command -v python3 >/dev/null 2>&1 || return 0
  local script=$HOME/c/claude-menu/claude-pretrust.py
  [[ -r $script ]] || return 0
  python3 "$script" "$PWD" 2>/dev/null
}

# _claude_menu starts pretrust in the background so it overlaps the picker
# (python3 alone is ~80ms) and leaves its pid here; the launch only has to wait
# for it. The direct launchers (claude-personal*) never set it and run it inline.
typeset -g _CLAUDE_PRETRUST_PID=

# Directory + branch, as tmux session names carry it after "claude-" (or
# "agy-", for the wrapper in ~/c/zsh/programs/agy.zsh).
_claude_session_slug() {
  local slug=$(basename "$PWD")
  local branch_name=$(git branch --show-current 2>/dev/null || true)
  [[ -n $branch_name ]] && slug+="-$branch_name"
  print -r -- "${slug//[.:\/]/-}"
}

_run_claude_cswap() {
  if [[ -n $_CLAUDE_PRETRUST_PID ]]; then
    wait $_CLAUDE_PRETRUST_PID 2>/dev/null
    _CLAUDE_PRETRUST_PID=
  else
    _claude_pretrust
  fi

  local profile=$1
  shift

  # --no-tmux, --new-session, --detached, and -e/--env are ours, not claude's —
  # strip them before anything is forwarded. -p/--print implies --no-tmux (no
  # interactive TUI) while still forwarding -p/--print to claude.
  # --dangerously-skip-permissions is also stripped because we add it ourselves.
  local -a rest=() extra_env=()
  local use_tmux=1 new_session=0 detached=0
  while (( $# )); do
    case $1 in
      --no-tmux) use_tmux=0 ;;
      --new-session) new_session=1 ;;
      --detached) detached=1 ;;
      -e|--env)
        if (( $# < 2 )); then
          print -u2 -- "claude-menu: $1 requires KEY=VAL"
          return 2
        fi
        shift
        extra_env+=("$1")
        ;;
      -e=*|--env=*)
        extra_env+=("${1#*=}")
        ;;
      -p|--print)
        use_tmux=0
        rest+=("$1")
        ;;
      --dangerously-skip-permissions) ;;
      *) rest+=("$1") ;;
    esac
    shift
  done
  set -- "${rest[@]}"

  # An empty profile means the default ~/.claude login, no cswap at all.
  # Every launch turns on Claude Code's experimental code mode. It goes through
  # env(1) as part of the command, not an export: a tmux session runs with the
  # tmux server's environment, not this shell's.
  local -a cmd=(env CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=1 "${extra_env[@]}")
  if [[ -n $profile ]]; then
    cmd+=(cswap run "$profile" -- --dangerously-skip-permissions)
  else
    cmd+=(claude --dangerously-skip-permissions)
  fi

  if (( ! use_tmux )); then
    # Someone else made the tmux session we run in (VVTerm runs
    # "clauto --no-tmux" inside its own): name the conversation after it.
    if [[ -n ${TMUX:-} ]]; then
      local outer_session
      if [[ -n ${TMUX_PANE:-} ]]; then
        outer_session=$(tmux display-message -p -t "$TMUX_PANE" '#S' 2>/dev/null || true)
      else
        outer_session=$(tmux display-message -p '#S' 2>/dev/null || true)
      fi
      [[ -n $outer_session ]] && cmd+=(--name "$outer_session")
    fi
    "${cmd[@]}" "$@"
    return $?
  fi

  local base="claude-$(_claude_session_slug)"

  local session_name=$base
  if (( new_session )); then
    # Dodge collisions with every session currently running.
    local -i n=1
    while tmux has-session -t "=$session_name" 2>/dev/null; do
      session_name="${base}-${n}"
      (( n++ ))
    done
  fi

  # The conversation takes the tmux session's name, so CloudCLI, the
  # transcript's custom-title, claude --resume and tmux all call it the same.
  cmd+=(--name "$session_name")

  # Passing argv as separate words avoids re-quoting through a shell. The zsh
  # wrapper holds the pane open when claude fails immediately (bad --resume id,
  # missing credentials); otherwise the pane would die before we attach and all
  # we'd ever see is tmux's "[exited]".
  if ! tmux has-session -t "=$session_name" 2>/dev/null; then
    tmux new-session -d -s "$session_name" -c "$PWD" \
      zsh -c '"$@"; s=$?; if (( s )); then print -u2 -- "\n[claude exited with status $s - press any key to close]"; read -k1; fi; exit $s' \
      _claude_launch "${cmd[@]}" "$@" || return $?
  fi

  if (( detached )); then
    print -r -- "$session_name"
    return 0
  fi

  # Inside tmux, move this client over; attaching would nest.
  if [[ -n ${TMUX:-} ]]; then
    tmux switch-client -t "=$session_name"
  else
    command tmux attach -t "=$session_name"
  fi
}

# Direct launchers for a specific account, bypassing the menu. The menu gets
# its own account list from `cswap list --json`, so these nicknames are only a
# convenience for launching one account by name (e.g. `claude-personal-2`).
# Which accounts the *menu* hides lives in the disabled state file instead
# (~/.config/claude-menu/disabled), toggled by the menu's disable/enable
# actions — see main.go.
typeset -ga CLAUDE_PROFILES=(claude-personal claude-personal-2 claude-personal-3)
typeset -gA CLAUDE_PROFILE_EMAILS=(
  claude-personal   guillermo.siliceo@gmail.com
  claude-personal-2 hola@grillermo.com
  claude-personal-3 claude@grillermo.com
)

claude-personal()   { _run_claude_cswap "$CLAUDE_PROFILE_EMAILS[claude-personal]" "$@" }
claude-personal-2() { _run_claude_cswap "$CLAUDE_PROFILE_EMAILS[claude-personal-2]" "$@" }
claude-personal-3() { _run_claude_cswap "$CLAUDE_PROFILE_EMAILS[claude-personal-3]" "$@" }

# The menu is a Go program built next to this file. Each machine builds its own
# (binaries aren't git-synced), so build lazily: when the ./claude-menu binary
# is missing or older than any source, rebuild it. Needs Go and the chicle
# checkout next door (../chicle, via the replace in go.mod).
typeset -g _CLAUDE_MENU_DIR=${${(%):-%x}:A:h}

_claude_menu_build() {
  local dir=$_CLAUDE_MENU_DIR
  local bin=$dir/claude-menu
  local -a src=($dir/*.go(N) $dir/go.mod(N))
  (( ${#src} )) || { print -u2 -- "claude-menu: no Go sources in $dir"; return 1; }

  # Up to date when the binary exists and nothing is newer than it.
  if [[ -x $bin ]]; then
    local f; local -i stale=0
    for f in $src; do [[ $f -nt $bin ]] && { stale=1; break }; done
    (( stale )) || return 0
  fi

  command -v go > /dev/null 2>&1 || {
    print -u2 -- "claude-menu: Go isn't installed; can't build the picker ($bin)"
    return 1
  }
  print -u2 -- "claude-menu: building the picker…"
  ( cd "$dir" && go build -o claude-menu . ) || {
    print -u2 -- "claude-menu: go build failed"
    return 1
  }
}

# Pick an account and launch it. The Go picker (built above) owns the account
# list, usage, the disabled state file and the disable/enable actions; here we
# just hand it our flags, take the chosen email off stdout, and run it. Quitting
# the picker (empty output / non-zero exit) aborts without launching.
#
#   --auto         let the picker choose the most-headroom account with no UI
#   --unattended   with --auto, when nobody qualifies, take the first account
#                  instead of showing the menu (for headless relaunches)
# Everything after those is claude's own argv: forwarded to the launch, and
# shown in the picker header.
#
# agy (the Antigravity CLI) competes as one more candidate, by its Gemini
# quota, when the launch is one it can take over: see _claude_agy_args.
_claude_menu() {
  local -i auto=0 unattended=0 with_agy=0
  [[ ${1:-} == --auto ]]       && { auto=1; shift }
  [[ ${1:-} == --unattended ]] && { unattended=1; shift }

  local -a agy_args=()
  if (( ! unattended )) && _claude_agy_args "$@"; then
    with_agy=1
    # Usage moves between launches, so --auto must first return to the session
    # this directory + branch already has, whichever program is in it.
    if (( auto && ! ${agy_args[(I)--new-session]} && ! ${agy_args[(I)--no-tmux]} )); then
      local slug=$(_claude_session_slug)
      if tmux has-session -t "=claude-$slug" 2>/dev/null; then
        with_agy=0
      elif tmux has-session -t "=agy-$slug" 2>/dev/null; then
        agy "${agy_args[@]}"
        return $?
      fi
    fi
  fi

  _claude_menu_build || return 1

  # No job-control chatter ("[1] 12345") for the background pretrust.
  setopt local_options no_monitor no_notify
  _claude_pretrust &
  _CLAUDE_PRETRUST_PID=$!

  local -a flags=()
  (( auto ))       && flags+=(--auto)
  (( unattended )) && flags+=(--unattended)
  (( with_agy ))   && flags+=(--with-agy)
  [[ -n "$*" ]]    && flags+=(--args "$*")

  local email
  email=$("$_CLAUDE_MENU_DIR/claude-menu" "${flags[@]}")
  local -i st=$?
  if (( st )) || [[ -z $email ]]; then
    # Not launching: still let pretrust finish rather than orphan it mid-write.
    wait $_CLAUDE_PRETRUST_PID 2>/dev/null
    _CLAUDE_PRETRUST_PID=
    return $(( st ? st : 1 ))
  fi

  if [[ $email == agy ]]; then
    wait $_CLAUDE_PRETRUST_PID 2>/dev/null
    _CLAUDE_PRETRUST_PID=
    agy "${agy_args[@]}"
    return $?
  fi

  _run_claude_cswap "$email" "$@"
}

# Whether agy can take this launch, leaving its argv in the caller's agy_args.
# Only our own tmux flags and one prompt carry over; any claude flag keeps the
# launch on Claude. So does a prompt that is a single word or a /command, which
# may be a claude subcommand (`claude mcp`) or skill.
_claude_agy_args() {
  whence -p agy >/dev/null || return 1
  # The bin/ shims source only this file, so fetch the wrapper when it's missing.
  if (( ! ${+functions[agy]} )); then
    [[ -r $HOME/c/zsh/programs/agy.zsh ]] || return 1
    source "$HOME/c/zsh/programs/agy.zsh"
  fi
  agy_args=()
  local arg
  local -i prompts=0
  for arg in "$@"; do
    case $arg in
      --no-tmux|--new-session) agy_args+=("$arg") ;;
      --dangerously-skip-permissions) ;;
      -*|/*) return 1 ;;
      *[[:space:]]*)
        (( prompts++ == 0 )) || return 1
        agy_args+=(-i "$arg")
        ;;
      *) return 1 ;;
    esac
  done
  return 0
}

# Whether claude's argv already names what to resume: --resume/-r (with or
# without an id), --resume=<id>, or --continue/-c.
_claude_resumes() {
  local arg
  for arg in "$@"; do
    case $arg in
      --resume|--resume=*|-r|--continue|-c) return 0 ;;
    esac
  done
  return 1
}

claude() {
  # --auto, --last and --unattended are ours: drop them wherever they are.
  # --last is --auto plus claude's own --continue (the newest conversation in
  # this directory).
  local -a auto=()
  if (( ${@[(I)--auto]} )); then
    auto=(--auto)
    set -- "${@:#--auto}"
  fi
  if (( ${@[(I)--last]} )); then
    auto=(--auto)
    set -- "${@:#--last}"
    _claude_resumes "$@" || set -- "$@" --continue
  fi
  if (( ${@[(I)--unattended]} )); then
    auto+=(--unattended)
    set -- "${@:#--unattended}"
  fi
  _claude_menu "${auto[@]}" "$@"
}
# Functions, not aliases: launchers like Herdr.app run `zsh -c clauton`, which
# doesn't expand aliases. unalias first so re-sourcing in an old shell works.
unalias cla clauto clauton 2>/dev/null || true
function cla { claude --last "$@"; }
function clauto { claude --auto "$@"; }
function clauton { clauto --new-session "$@"; }

# cmux's shell integration redefines claude() from its first precmd hook
# (_cmux_fix_path), after ~/.zshrc has run, which drops --last and the menu.
# This hook is added later, so it runs right after that one: take claude back,
# then remove itself. `command claude` still goes through cmux's PATH shim.
if [[ -n ${CMUX_SHELL_INTEGRATION:-} ]]; then
  typeset -g _CLAUDE_MENU_FN=$functions[claude]
  _claude_menu_reclaim() {
    functions[claude]=$_CLAUDE_MENU_FN
    precmd_functions=(${precmd_functions:#_claude_menu_reclaim})
  }
  precmd_functions+=(_claude_menu_reclaim)
fi
