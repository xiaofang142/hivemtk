#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TEST_ROOT="$(mktemp -d "${TMPDIR:-/tmp}/deploy-api-rollback-test.XXXXXX")"
trap 'rm -rf -- "${TEST_ROOT}"' EXIT
mkdir -p "${TEST_ROOT}/bin"

cat > "${TEST_ROOT}/bin/git" <<'STUB'
#!/usr/bin/env bash
case "$*" in
  'rev-parse --abbrev-ref HEAD') printf 'master\n' ;;
  'rev-parse HEAD') printf '2222222222222222222222222222222222222222\n' ;;
  'rev-parse --short '*) printf '2222222\n' ;;
  'status --porcelain -- user-server/') ;;
  'branch -r --contains HEAD') printf '  upstream/master\n' ;;
  'cat-file -e '*) ;;
  'log --oneline '*) printf '2222222 fix(deploy): fixture\n' ;;
  *) exit 90 ;;
esac
STUB
cat > "${TEST_ROOT}/bin/go" <<'STUB'
#!/usr/bin/env bash
case "$1" in
  vet) exit 0 ;;
  build)
    while [ "$#" -gt 0 ]; do
      if [ "$1" = '-o' ]; then printf 'synthetic-new-binary\n' > "$2"; exit 0; fi
      shift
    done ;;
esac
exit 90
STUB
cat > "${TEST_ROOT}/bin/file" <<'STUB'
#!/usr/bin/env bash
printf 'fixture ELF x86-64\n'
STUB
cat > "${TEST_ROOT}/bin/sleep" <<'STUB'
#!/usr/bin/env bash
exit 0
STUB
cat > "${TEST_ROOT}/bin/ssh" <<'STUB'
#!/usr/bin/env bash
printf 'remote|%s\n' "${!#}" >> "${CASE_ROOT}/events.log"
exec /bin/bash -c "${!#}"
STUB
cat > "${TEST_ROOT}/bin/scp" <<'STUB'
#!/usr/bin/env bash
printf 'upload\n' >> "${CASE_ROOT}/events.log"
destination="${!#}"
exec /bin/cp "${@: -2:1}" "${destination#*:}"
STUB
cat > "${TEST_ROOT}/bin/cp" <<'STUB'
#!/usr/bin/env bash
case "$*" in
  *user-server.bak-*' '*user-server)
    printf 'restore\n' >> "${CASE_ROOT}/events.log"
    [ "${SCENARIO}" != restore_failure ] || exit 74 ;;
esac
exec /bin/cp "$@"
STUB
cat > "${TEST_ROOT}/bin/docker" <<'STUB'
#!/usr/bin/env bash
case "$1" in
  inspect) printf 'sha256:fixture\n' ;;
  tag) printf 'tag|%s\n' "$*" >> "${CASE_ROOT}/events.log" ;;
  exec)
    shift
    [ "$1" != -i ] || shift
    [ "$1" = mtk-postgres ] || exit 90
    shift
    export POSTGRES_USER=fixture POSTGRES_DB=fixturedb
    exec "$@" ;;
  compose)
    shift
    case "$1" in
      stop)
        printf 'stop\n' >> "${CASE_ROOT}/events.log"
        [ "${SCENARIO}" != stop_failure ] || exit 75
        touch "${CASE_ROOT}/stopped" ;;
      up)
        if [ ! -f "${CASE_ROOT}/after" ]; then
          printf 'new-start\n' >> "${CASE_ROOT}/events.log"
          touch "${CASE_ROOT}/after"
          case "${SCENARIO}" in
            missing_backup) rm -- "${REMOTE_DIR}"/user-server.bak-* ;;
            altered_backup) printf 'synthetic-altered-backup\n' > "${REMOTE_DIR}"/user-server.bak-* ;;
          esac
          case "${SCENARIO}" in
            initial_health_failure) exit 0 ;;
            successful_deploy) exit 0 ;;
            *) exit 71 ;;
          esac
        else
          printf 'old-start\n' >> "${CASE_ROOT}/events.log"
          rm -f -- "${CASE_ROOT}/stopped"
          [ "${SCENARIO}" != rollback_build_failure ] || exit 72
          touch "${CASE_ROOT}/old-started"
        fi ;;
      *) exit 90 ;;
    esac ;;
  *) exit 90 ;;
esac
STUB
cat > "${TEST_ROOT}/bin/psql" <<'STUB'
#!/usr/bin/env bash
phase=before
[ ! -f "${CASE_ROOT}/after" ] || phase=after
printf 'schema-%s\n' "${phase}" >> "${CASE_ROOT}/events.log"
cat > "${CASE_ROOT}/query-${phase}.sql"
case "${SCENARIO}" in
  compatible_legacy_platform_three) columns='platform,msg_id,conversation_id'; key_count=3 ;;
  compatible_legacy_platform_four) columns='group_code,msg_id,conversation_id,direction'; key_count=4 ;;
  compatible_legacy_account_five) columns='group_code,account_id,msg_id,conversation_id,direction'; key_count=5 ;;
  compatible_legacy_tenant_four) columns='tenant_id,group_code,msg_id,conversation_id'; key_count=4 ;;
  compatible_five) columns='tenant_id,group_code,msg_id,conversation_id,direction'; key_count=5 ;;
  compatible_six) columns='tenant_id,group_code,account_id,msg_id,conversation_id,direction'; key_count=6 ;;
  compatible_pre_migration) columns='tenant_id,platform,account_id,msg_id,conversation_id,direction'; key_count=6 ;;
  *) columns='tenant_id,group_code,msg_id,conversation_id,direction'; key_count=5 ;;
esac
constraint_backed=false
if [ "${SCENARIO}" = before_constraint_backed ] || { [ "${SCENARIO}" = after_constraint_backed ] && [ "${phase}" = after ]; }; then
  constraint_backed=true
fi
if [ "${phase}" = before ]; then
  case "${SCENARIO}" in
    before_read_failure) exit 76 ;;
    before_unknown) printf 'unknown\n'; exit 0 ;;
  esac
else
  case "${SCENARIO}" in
    schema_changed) columns='tenant_id,group_code,account_id,msg_id,conversation_id,direction' ;;
    after_read_failure) exit 77 ;;
    after_unknown) printf 'unknown\n'; exit 0 ;;
    after_empty) exit 0 ;;
    after_non_unique)
      printf 'message-hub-v2|fixturedb|public|uni_message_hub_platform_msg_conv|%s|false|true|true|true|false|false|false|false|btree|5|5|aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa|cccccccccccccccccccccccccccccccc\n' "${columns}"
      exit 0 ;;
    after_invalid)
      printf 'message-hub-v2|fixturedb|public|uni_message_hub_platform_msg_conv|%s|true|false|false|true|false|false|false|false|btree|5|5|aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa|cccccccccccccccccccccccccccccccc\n' "${columns}"
      exit 0 ;;
    after_partial)
      printf 'message-hub-v2|fixturedb|public|uni_message_hub_platform_msg_conv|%s|true|true|true|true|true|false|false|false|btree|5|5|aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa|cccccccccccccccccccccccccccccccc\n' "${columns}"
      exit 0 ;;
    changed_fingerprint)
      printf 'message-hub-v2|fixturedb|public|uni_message_hub_platform_msg_conv|%s|true|true|true|true|false|false|false|%s|btree|%s|%s|bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb|cccccccccccccccccccccccccccccccc\n' "${columns}" "${constraint_backed}" "${key_count}" "${key_count}"
      exit 0 ;;
    unique_schema_changed)
      printf 'message-hub-v2|fixturedb|public|uni_message_hub_platform_msg_conv|%s|true|true|true|true|false|false|false|%s|btree|%s|%s|aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa|dddddddddddddddddddddddddddddddd\n' "${columns}" "${constraint_backed}" "${key_count}" "${key_count}"
      exit 0 ;;
  esac
fi
if [ "${SCENARIO}" = after_non_unique ] && [ "${phase}" = after ]; then
  printf 'message-hub-v2|fixturedb|public|uni_message_hub_platform_msg_conv|%s|false|true|true|true|false|false|false|%s|btree|%s|%s|aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa|cccccccccccccccccccccccccccccccc\n' "${columns}" "${constraint_backed}" "${key_count}" "${key_count}"
  exit 0
fi
printf 'message-hub-v2|fixturedb|public|uni_message_hub_platform_msg_conv|%s|true|true|true|true|false|false|false|%s|btree|%s|%s|aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa|cccccccccccccccccccccccccccccccc\n' "${columns}" "${constraint_backed}" "${key_count}" "${key_count}"
STUB
cat > "${TEST_ROOT}/bin/curl" <<'STUB'
#!/usr/bin/env bash
if { [ -f "${CASE_ROOT}/old-started" ] && [ "${SCENARIO}" != rollback_health_failure ]; } || [ "${SCENARIO}" = successful_deploy ]; then
  printf '{"status":"ok"}\n'
else
  printf '{"status":"failed"}\n'
  exit 22
fi
STUB
chmod +x "${TEST_ROOT}"/bin/*

run_case() {
  local scenario="$1" failure_action="${2:-rollback}" case_root case_repo exit_code
  local deployment_arguments=(--skip-tests --health-only)
  if [ "${failure_action}" = stop ]; then
    deployment_arguments+=(--fail-stop)
  fi
  case_root="${TEST_ROOT}/${scenario}-${failure_action}"
  case_repo="${case_root}/repo"
  mkdir -p "${case_repo}/deploy" "${case_repo}/user-server" "${case_root}/remote" "${case_root}/temp"
  cp "${SCRIPT_DIR}/deploy-api.sh" "${SCRIPT_DIR}/test_gate.sh" "${case_repo}/deploy/"
  for support_file in message_hub_schema.sh message_hub_schema.sql; do
    if [ -f "${SCRIPT_DIR}/${support_file}" ]; then cp "${SCRIPT_DIR}/${support_file}" "${case_repo}/deploy/"; fi
  done
  printf '%s\n' '{"deployed_sha":"1111111111111111111111111111111111111111","default_credential_probe":"ok"}' > "${case_repo}/deploy/.api-deploy-state.json"
  printf 'synthetic-old-binary\n' > "${case_root}/remote/user-server"
  mkdir -p "${case_repo}/scripts"
  printf 'touch "$CASE_ROOT/probe-invoked"\n' > "${case_repo}/scripts/check-admin-default-credential.sh"
  : > "${case_root}/events.log"
  exit_code=0
  PATH="${TEST_ROOT}/bin:${PATH}" CASE_ROOT="${case_root}" SCENARIO="${scenario}" \
    REMOTE_DIR="${case_root}/remote" HIVE_REMOTE_DIR="${case_root}/remote" HIVE_SSH_HOST=fixture \
    TMPDIR="${case_root}/temp" bash "${case_repo}/deploy/deploy-api.sh" "${deployment_arguments[@]}" \
    > "${case_root}/output.log" 2>&1 || exit_code=$?
  if ! python3 - "${case_root}" "${scenario}" "${exit_code}" "${failure_action}" <<'PY'
from pathlib import Path
import sys

root, scenario, exit_code = Path(sys.argv[1]), sys.argv[2], int(sys.argv[3])
failure_action = sys.argv[4]
events = (root / 'events.log').read_text().splitlines()
output = (root / 'output.log').read_text()
query_file = root / 'query-before.sql'
assert query_file.is_file() and 'unique_schema AS' in query_file.read_text(), 'entrypoint did not execute the actual read-only schema query'
if scenario == 'successful_deploy':
    assert exit_code == 0, 'a healthy deployment must complete'
    assert events.index('schema-before') < events.index('upload') < events.index('new-start')
    state = (root / 'repo/deploy/.api-deploy-state.json').read_text()
    assert 'message_hub_schema_identity' in state and 'message_hub_schema_sha256' in state
    assert 'message-hub-v2|' in state
    assert '"default_credential_probe": "inconclusive"' in state
    if failure_action == 'stop':
        assert '"failure_action": "stop"' in state
    assert not (root / 'probe-invoked').exists()
    assert not any(event.startswith('tag|docker tag mtk-user-server:rollback-') for event in events)
    raise SystemExit(0)
assert exit_code != 0, 'a failed deployment must return nonzero'
assert 'schema-before' in events, 'entrypoint did not record the pre-deployment schema'
if scenario.startswith('before_'):
    assert 'upload' not in events and 'new-start' not in events, 'failed precheck modified the deployment'
    assert (root / 'remote/user-server').read_text() == 'synthetic-old-binary\n'
else:
    if scenario.startswith('compatible_legacy_'):
        assert 'upload' in events and 'new-start' in events, f'known legacy shape was rejected before upload: {scenario}'
    assert events.index('schema-before') < events.index('upload') < events.index('new-start')
    assert 'stop' in events, 'rollback did not stop the target service'
    if failure_action == 'stop':
        assert 'restore' not in events and 'old-start' not in events, 'fail-stop restored or started an incompatible old worker'
        assert events.count('stop') == 1, 'fail-stop did not make exactly one stop attempt'
        assert 'schema-after' not in events, 'fail-stop entered the binary rollback path'
        assert (root / 'remote/user-server').read_text() == 'synthetic-new-binary\n'
        if scenario == 'stop_failure':
            assert '无法停止目标服务' in output, 'a failed stop must be reported explicitly'
        else:
            assert (root / 'stopped').exists(), 'fail-stop did not leave the service stopped'
            assert '失败停机' in output
        assert '2222222222222222222222222222222222222222' not in (root / 'repo/deploy/.api-deploy-state.json').read_text(), 'failed deployment was recorded as successful'
        assert not (root / 'probe-invoked').exists()
        raise SystemExit(0)
    if scenario == 'stop_failure':
        assert 'restore' not in events and 'old-start' not in events
    else:
        assert events.index('stop') < events.index('schema-after'), 'schema comparison ran before stopping the failed writer'
        if scenario in ('schema_changed', 'after_read_failure', 'after_unknown', 'after_empty', 'after_non_unique', 'after_invalid', 'after_partial', 'after_constraint_backed', 'changed_fingerprint', 'unique_schema_changed', 'missing_backup', 'altered_backup'):
            assert 'restore' not in events and 'old-start' not in events, 'unsafe rollback restored or started the old binary'
            assert (root / 'stopped').exists(), 'refused rollback left the service running'
            assert (root / 'remote/user-server').read_text() == 'synthetic-new-binary\n'
        else:
            assert events.index('schema-after') < events.index('restore'), 'restore preceded the compatibility guard'
            if scenario == 'restore_failure':
                assert 'old-start' not in events and (root / 'stopped').exists()
            else:
                assert events.index('restore') < events.index('old-start')
                assert (root / 'remote/user-server').read_text() == 'synthetic-old-binary\n'
                if scenario in ('rollback_build_failure', 'rollback_health_failure'):
                    assert events[-1] == 'stop' and (root / 'stopped').exists()
                else:
                    assert '回滚成功' in output
    assert not any(event.startswith('tag|docker tag mtk-user-server:rollback-') for event in events), 'ineffective image fallback still ran'
    assert not list((root / 'temp').glob('deploy-message-schema.*')), 'deployment left an unnecessary schema temp file'
PY
  then
    cat "${case_root}/events.log" "${case_root}/output.log" >&2
    return 1
  fi
  printf 'PASS %s %s\n' "${scenario}" "${failure_action}"
}

run_case compatible_five
run_case compatible_six
run_case compatible_pre_migration
run_case compatible_pre_migration stop
run_case compatible_legacy_platform_three
run_case compatible_legacy_platform_four
run_case compatible_legacy_account_five
run_case compatible_legacy_tenant_four
run_case schema_changed
run_case before_read_failure
run_case before_unknown
run_case before_constraint_backed
run_case after_read_failure
run_case after_unknown
run_case after_empty
run_case after_non_unique
run_case after_invalid
run_case after_partial
run_case after_constraint_backed
run_case changed_fingerprint
run_case unique_schema_changed
run_case stop_failure
run_case missing_backup
run_case altered_backup
run_case restore_failure
run_case rollback_build_failure
run_case rollback_health_failure
run_case initial_health_failure
run_case successful_deploy
run_case compatible_five stop
run_case initial_health_failure stop
run_case stop_failure stop
run_case successful_deploy stop
