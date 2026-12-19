#!/usr/bin/env bash
# Run the project's dev server (`just dev`) in the background while you verify.
#
#   devserver.sh start [--timeout SECONDS]   start it, wait until it answers, print its URL (default timeout 60)
#   devserver.sh url                         print the URL of the running server
#   devserver.sh stop                        stop it and every process it started
#
# The URL is the first http://localhost:<port> or http://127.0.0.1:<port> the
# server prints, so it works whichever port the server ends up on.
#
# The record of what's running and the server's log live in
# .git/unslop-devserver/ (one per worktree): git never tracks or shows them.
set -euo pipefail

usage() { sed -n '2,12p' "$0" | sed 's/^# \{0,1\}//'; }
die() { echo "devserver: $*" >&2; exit 1; }

root=$(git rev-parse --show-toplevel 2>/dev/null) || die "run this inside a git repository"
state_dir="$(git rev-parse --absolute-git-dir)/unslop-devserver"
state="$state_dir/state.json"
log="$state_dir/dev.log"
self=".claude/skills/unslop-verify/bin/devserver.sh"

# server_pids prints the recorded server's processes: everything in its process
# group, plus descendants that moved to a group of their own. Prints nothing
# once they're all gone.
server_pids() {
  local pgid started leader_started table pid ppid group found=" " added=1
  pgid=$(jq -r .pgid "$state")
  started=$(jq -r .started "$state")
  # The leader's PID alive with a different start time means the PID was reused
  # after our group ended, so that process isn't ours.
  if leader_started=$(ps -o lstart= -p "$pgid") && [ "$leader_started" != "$started" ]; then
    return 0
  fi
  table=$(ps -A -o pid= -o ppid= -o pgid=)
  while read -r pid ppid group; do
    if [ "$group" = "$pgid" ]; then found="$found$pid "; fi
  done <<< "$table"
  while [ "$added" = 1 ]; do
    added=0
    while read -r pid ppid group; do
      case "$found" in *" $pid "*) continue ;; esac
      case "$found" in *" $ppid "*) found="$found$pid "; added=1 ;; esac
    done <<< "$table"
  done
  for pid in $found; do echo "$pid"; done
}

# split_url URL sets host, port and path from an http://host:port/path URL.
split_url() {
  [[ $1 =~ ^http://([^:/]+):([0-9]+)(/.*)?$ ]] || die "can't read host and port from $1"
  host=${BASH_REMATCH[1]}
  port=${BASH_REMATCH[2]}
  path=${BASH_REMATCH[3]:-/}
}

# port_open HOST PORT succeeds if something accepts connections there.
port_open() ( exec 2>/dev/null 3<>"/dev/tcp/$1/$2" )

# http_responds HOST PORT PATH succeeds if an HTTP server answers there, with any status.
http_responds() (
  local status=""
  exec 2>/dev/null 3<>"/dev/tcp/$1/$2" || exit 1
  printf 'GET %s HTTP/1.0\r\nHost: %s:%s\r\n\r\n' "$3" "$1" "$2" >&3
  read -r -t 5 status <&3 || exit 1
  [[ $status == HTTP/* ]]
)

# printed_url prints the first local URL in the log, without color codes, or
# nothing if the server hasn't printed one yet.
printed_url() {
  local esc
  esc=$(printf '\033')
  sed "s/${esc}\[[0-9;]*m//g" "$log" \
    | grep -Eo 'http://(localhost|127\.0\.0\.1):[0-9]+(/[A-Za-z0-9._~/-]*)?' \
    | head -n 1 || true
}

# stop_server stops the recorded server, confirms each process and the port are
# gone, and removes the record. Returns non-zero if anything survived.
stop_server() {
  local pgid url pids pid survivors="" count=0 tries=0 host port path
  pgid=$(jq -r .pgid "$state")
  url=$(jq -r '.url // empty' "$state")
  pids=$(server_pids)
  for pid in $pids; do count=$((count + 1)); done
  if [ -n "$pids" ]; then
    # The group signal also reaches processes started since server_pids looked.
    kill -TERM -- "-$pgid" 2>/dev/null || true # the group is empty if only moved-out descendants remain
    for pid in $pids; do
      kill -TERM "$pid" 2>/dev/null || true # it may have exited after the group signal; checked below
    done
  fi
  while [ "$tries" -lt 50 ]; do
    survivors=""
    for pid in $pids $(server_pids); do
      if kill -0 "$pid" 2>/dev/null; then
        case " $survivors " in *" $pid "*) ;; *) survivors="$survivors $pid" ;; esac
      fi
    done
    [ -z "$survivors" ] && break
    sleep 0.2
    tries=$((tries + 1))
  done
  if [ -n "$survivors" ]; then
    echo "devserver: these dev server processes are still running 10s after SIGTERM:" >&2
    for pid in $survivors; do ps -o pid=,command= -p "$pid" >&2 || true; done # it may exit as we list it
    echo "devserver: stop them by PID (kill -KILL <pid>), then run $self stop again." >&2
    return 1
  fi
  if [ -n "$url" ]; then
    split_url "$url"
    if port_open "$host" "$port"; then
      echo "devserver: all $count processes stopped, but $host:$port still accepts connections." >&2
      return 1
    fi
    echo "devserver: stopped $count processes; $host:$port is free."
  else
    echo "devserver: stopped $count processes."
  fi
  rm -f "$state"
}

# fail_start shows why start failed and the end of the log, stops everything it
# launched, and exits non-zero.
fail_start() {
  echo "devserver: $1" >&2
  echo "devserver: last lines of $log:" >&2
  tail -n 40 "$log" >&2
  stop_server >&2 || true # stop_server already reported what survived; start fails either way
  exit 1
}

cmd_start() {
  local timeout=60 pgid started url="" deadline host port path
  while [ $# -gt 0 ]; do
    case "$1" in
      --timeout)
        [[ ${2:-} =~ ^[0-9]+$ ]] || die "--timeout needs a number of seconds"
        timeout=$2
        shift 2
        ;;
      *) die "unknown argument: $1 (see --help)" ;;
    esac
  done
  mkdir -p "$state_dir"
  if [ -f "$state" ]; then
    if [ -n "$(server_pids)" ]; then
      die "a dev server is already running ($(jq -r '.url // "still starting"' "$state")). Stop it first: $self stop"
    fi
    rm "$state"
  fi

  cd "$root"
  # Job control gives the server its own process group, so stop can signal
  # just, the package manager and the server together, and nothing else.
  set -m
  just dev > "$log" 2>&1 < /dev/null &
  pgid=$!
  set +m
  started=$(ps -o lstart= -p "$pgid") || {
    tail -n 40 "$log" >&2
    die "just dev exited immediately"
  }
  jq -n --argjson pgid "$pgid" --arg started "$started" '{pgid: $pgid, started: $started, url: null}' > "$state"

  deadline=$((SECONDS + timeout))
  while [ "$SECONDS" -lt "$deadline" ]; do
    [ -n "$(server_pids)" ] || fail_start "just dev exited before the server answered."
    if [ -z "$url" ]; then
      url=$(printed_url)
      if [ -n "$url" ]; then
        jq --arg url "$url" '.url = $url' "$state" > "$state.new"
        mv "$state.new" "$state"
      fi
    fi
    if [ -n "$url" ]; then
      split_url "$url"
      if http_responds "$host" "$port" "$path"; then
        echo "$url"
        return 0
      fi
    fi
    sleep 0.5
  done
  if [ -n "$url" ]; then
    fail_start "the server printed $url but it didn't answer within ${timeout}s."
  fi
  fail_start "the server didn't print an http://localhost:<port> or http://127.0.0.1:<port> URL within ${timeout}s."
}

cmd_url() {
  if [ ! -f "$state" ] || [ -z "$(server_pids)" ]; then
    die "no dev server is running. Start one with: $self start"
  fi
  local url
  url=$(jq -r '.url // empty' "$state")
  [ -n "$url" ] || die "the dev server is still starting and hasn't printed its URL yet."
  echo "$url"
}

cmd_stop() {
  if [ ! -f "$state" ]; then
    echo "devserver: no dev server recorded, nothing to stop."
    return 0
  fi
  stop_server
}

case "${1:-}" in
  start) shift; cmd_start "$@" ;;
  url) cmd_url ;;
  stop) cmd_stop ;;
  -h | --help | help) usage ;;
  *) usage >&2; exit 2 ;;
esac
