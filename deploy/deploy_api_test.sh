#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TEST_ROOT="$(mktemp -d "${TMPDIR:-/tmp}/deploy-api-test.XXXXXX")"
TEST_ROOT="$(cd "${TEST_ROOT}" && pwd)"
trap 'rm -rf -- "${TEST_ROOT}"' EXIT

mkdir -p "${TEST_ROOT}/bin"
cat > "${TEST_ROOT}/bin/git" <<'EOF'
#!/usr/bin/env bash
case "$*" in
  'rev-parse --abbrev-ref HEAD') printf 'master\n' ;;
  'rev-parse HEAD') printf '2222222222222222222222222222222222222222\n' ;;
  'rev-parse --short '*) printf '2222222\n' ;;
  'status --porcelain -- user-server/') ;;
  'branch -r --contains HEAD') printf '  upstream/master\n' ;;
  'cat-file -e '*) ;;
  'log --oneline '*) printf '2222222 fix(release): fixture\n' ;;
  *) printf 'unexpected git command: %s\n' "$*" >&2; exit 90 ;;
esac
EOF

cat > "${TEST_ROOT}/bin/go" <<'EOF'
#!/usr/bin/env bash
printf 'go|%s|%s\n' "$PWD" "$*" >> "${COMMAND_LOG}"
case "$1" in
  vet) exit 0 ;;
  build) printf 'fixture stopped before artifact creation\n' >&2; exit 73 ;;
  test) printf 'raw go test bypassed the canonical test entrypoint\n' >&2; exit 74 ;;
  *) exit 90 ;;
esac
EOF

cat > "${TEST_ROOT}/bin/make" <<'EOF'
#!/usr/bin/env bash
printf 'make|%s|%s\n' "$PWD" "$*" >> "${COMMAND_LOG}"
case "${TEST_OUTCOME}" in
  green) printf 'ok\thivemtk-user/internal/service\t0.001s\n'; exit 0 ;;
  business_failure) printf '%s\n' '--- FAIL: TestReleaseBusinessFailure (0.00s)' '    unexpected business result'; printf 'FAIL\thivemtk-user/internal/service\t0.001s\n'; exit 1 ;;
  nonzero_after_green) printf 'ok\thivemtk-user/internal/service\t0.001s\n'; exit 1 ;;
  *) exit 90 ;;
esac
EOF

for command in ssh scp; do
  cat > "${TEST_ROOT}/bin/${command}" <<'EOF'
#!/usr/bin/env bash
printf 'network|%s\n' "$*" >> "${COMMAND_LOG}"
exit 99
EOF
done
chmod +x "${TEST_ROOT}"/bin/*

run_case() {
  local outcome="$1" case_root case_repo command_log exit_code
  case_root="${TEST_ROOT}/${outcome}"
  case_repo="${case_root}/repo"
  command_log="${case_root}/commands.log"
  mkdir -p "${case_repo}/deploy" "${case_repo}/user-server" "${case_root}/temp"
  cp "${SCRIPT_DIR}/deploy-api.sh" "${case_repo}/deploy/deploy-api.sh"
  cp "${SCRIPT_DIR}/test_gate.sh" "${case_repo}/deploy/test_gate.sh"
  cp "${SCRIPT_DIR}/message_hub_schema.sh" "${case_repo}/deploy/message_hub_schema.sh"
  cp "${SCRIPT_DIR}/message_hub_schema.sql" "${case_repo}/deploy/message_hub_schema.sql"
  printf '%s\n' '{"deployed_sha":"1111111111111111111111111111111111111111","default_credential_probe":"ok"}' > "${case_repo}/deploy/.api-deploy-state.json"
  : > "${command_log}"

  exit_code=0
  PATH="${TEST_ROOT}/bin:${PATH}" COMMAND_LOG="${command_log}" TEST_OUTCOME="${outcome}" \
    TMPDIR="${case_root}/temp" bash "${case_repo}/deploy/deploy-api.sh" \
    > "${case_root}/output.log" 2>&1 || exit_code=$?

  if ! grep -Fqx "make|${case_repo}|test-go" "${command_log}"; then
    printf 'FAIL %s: normal deployment did not run make test-go from the repository root\n' "${outcome}" >&2
    cat "${command_log}" "${case_root}/output.log" >&2
    return 1
  fi
  if grep -Eq '^network\||^go\|[^|]*\|test( |$)' "${command_log}"; then
    printf 'FAIL %s: unexpected network access or raw go test\n' "${outcome}" >&2
    cat "${command_log}" >&2
    return 1
  fi
  if [ "${exit_code}" = "0" ]; then
    printf 'FAIL %s: fixture should stop before deployment\n' "${outcome}" >&2
    return 1
  fi

  case "${outcome}" in
    green)
      grep -Eq '^go\|[^|]*\|build ' "${command_log}"
      grep -Fq 'go test 全绿（rc=0）' "${case_root}/output.log"
      ;;
    *)
      if grep -Eq '^go\|[^|]*\|build ' "${command_log}"; then
        printf 'FAIL %s: failed full test gate reached cross compilation\n' "${outcome}" >&2
        return 1
      fi
      grep -Fq '判定=BLOCK' "${case_root}/output.log"
      ;;
  esac
  printf 'PASS %s\n' "${outcome}"
}

run_case green
run_case business_failure
run_case nonzero_after_green
