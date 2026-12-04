#!/usr/bin/env bash
set -u

SELF_PID=$$
PARENT_PID=$PPID
SLOT_DIR="${TMPDIR:-/tmp}/hivemtk-go-heavy-slot"
AVAILABLE_MEMORY_FLOOR_BYTES=$((512 * 1024 * 1024))
owner_pid=""

release_heavy_slot() {
  [ -f "${SLOT_DIR}/owner.pid" ] || return 0
  recorded_pid="$(cat "${SLOT_DIR}/owner.pid" 2>/dev/null || true)"
  [ "$recorded_pid" = "$SELF_PID" ] || return 0
  rm -f "${SLOT_DIR}/owner.pid"
  rmdir "${SLOT_DIR}" 2>/dev/null || true
}

acquire_heavy_slot() {
  if mkdir "${SLOT_DIR}" 2>/dev/null; then
    printf '%s\n' "$SELF_PID" > "${SLOT_DIR}/owner.pid"
    trap 'release_heavy_slot' EXIT
    return 0
  fi
  owner_pid="$(cat "${SLOT_DIR}/owner.pid" 2>/dev/null || true)"
  if [ -n "$owner_pid" ] && ! kill -0 "$owner_pid" 2>/dev/null; then
    rm -f "${SLOT_DIR}/owner.pid"
    rmdir "${SLOT_DIR}" 2>/dev/null || true
    if mkdir "${SLOT_DIR}" 2>/dev/null; then
      printf '%s\n' "$SELF_PID" > "${SLOT_DIR}/owner.pid"
      trap 'release_heavy_slot' EXIT
      return 0
    fi
  fi
  return 1
}

available_memory_bytes() {
  vm_stat_text="$(vm_stat)"
  page_size="$(printf '%s\n' "$vm_stat_text" | awk '/page size of/ {print $8}')"
  free_pages="$(printf '%s\n' "$vm_stat_text" | awk '/Pages free/ {gsub(/\./, "", $3); print $3}')"
  inactive_pages="$(printf '%s\n' "$vm_stat_text" | awk '/Pages inactive/ {gsub(/\./, "", $3); print $3}')"
  speculative_pages="$(printf '%s\n' "$vm_stat_text" | awk '/Pages speculative/ {gsub(/\./, "", $3); print $3}')"
  for page_count in "$page_size" "$free_pages" "$inactive_pages" "$speculative_pages"; do
    case "$page_count" in
      ''|*[!0-9]*) printf '0\n'; return 0 ;;
    esac
  done
  printf '%s\n' "$(( (free_pages + inactive_pages + speculative_pages) * page_size ))"
}

active_go_process_lines() {
  ps -axo pid=,ppid=,comm=,args= 2>/dev/null | awk -v self="$SELF_PID" -v parent="$PARENT_PID" '
    {
      process_id = $1 + 0
      executable = $4
      command_name[process_id] = $3
      sub(/^.*\//, "", command_name[process_id])
      command_arguments[process_id] = $0
      sub(/^[[:space:]]*[0-9]+[[:space:]]+[0-9]+[[:space:]]+[^[:space:]]+[[:space:]]+/, "", command_arguments[process_id])
      if (executable ~ /\/go-build[^\/]*\/[^\/]+\/exe\// && executable !~ /\.test$/) {
        running_child[$2 + 0] = 1
      }
    }
    END {
      for (process_id in command_name) {
        if (process_id == self || process_id == parent) continue
        name = command_name[process_id]
        if (name == "go" && running_child[process_id] &&
            command_arguments[process_id] ~ /^([^[:space:]]*\/)?go[[:space:]]+run([[:space:]]|$)/) continue
        if (name == "go" || name == "compile" || name == "link" || name == "vet" || name ~ /\.test$/) {
          print process_id, command_arguments[process_id]
        }
      }
    }
  '
}

is_heavy_go_command() {
  for go_argument in "$@"; do
    case "$go_argument" in
      './...'|*'./internal/service'*|'-race'*) return 0 ;;
    esac
  done
  return 1
}

has_parallel_flag() {
  for go_argument in "$@"; do
    case "$go_argument" in
      '-p'|'-p='*) return 0 ;;
    esac
  done
  return 1
}

run_go_command() {
  go_subcommand="$1"
  shift
  go_arguments=("$go_subcommand")
  if [ "$go_subcommand" = "test" ] || [ "$go_subcommand" = "build" ]; then
    has_parallel_flag "$@" || go_arguments+=(-p 1)
  fi
  if [ "$go_subcommand" = "build" ]; then
    go_arguments+=(-trimpath)
  fi
  go_arguments+=("$@")
  printf 'RUN GOMAXPROCS=2 go %s\n' "${go_arguments[*]}"
  GOMAXPROCS=2 go "${go_arguments[@]}"
}

main() {
  available_bytes="$(available_memory_bytes)"
  if [ "$available_bytes" -lt "$AVAILABLE_MEMORY_FLOOR_BYTES" ]; then
    printf 'BLOCK available memory %s MiB below floor %s MiB\n' \
      "$((available_bytes / 1024 / 1024))" "$((AVAILABLE_MEMORY_FLOOR_BYTES / 1024 / 1024))" >&2
    return 1
  fi
  if [ "$#" -eq 0 ]; then
    printf 'PRECHECK available memory %s MiB\n' "$((available_bytes / 1024 / 1024))"
    active_go_process_lines
    return 0
  fi
  if [ "$1" != "go" ]; then
    printf 'BLOCK unsupported command %s\n' "$1" >&2
    return 2
  fi
  shift
  go_subcommand="${1:-}"
  case "$go_subcommand" in
    test|build|vet) ;;
    *) printf 'BLOCK unsupported go subcommand %s\n' "$go_subcommand" >&2; return 2 ;;
  esac
  shift
  heavy_command=0
  is_heavy_go_command "$@" && heavy_command=1
  if [ "$heavy_command" -eq 1 ]; then
    other_processes="$(active_go_process_lines)"
    if [ -n "$other_processes" ]; then
      printf 'BLOCK heavy go command while other sessions build:\n%s\n' "$other_processes" >&2
      return 1
    fi
    if ! acquire_heavy_slot; then
      printf 'BLOCK heavy slot held by pid %s\n' "${owner_pid:-unknown}" >&2
      return 1
    fi
  fi
  run_go_command "$go_subcommand" "$@"
  command_status=$?
  release_heavy_slot
  return "$command_status"
}

main "$@"
