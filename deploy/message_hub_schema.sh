#!/usr/bin/env bash

message_hub_schema_is_known() {
  local identity="$1" version database schema index columns unique valid ready live partial expression deferrable constraint_backed access_method key_columns index_columns definition_hash unique_definitions_hash extra
  IFS='|' read -r version database schema index columns unique valid ready live partial expression deferrable constraint_backed access_method key_columns index_columns definition_hash unique_definitions_hash extra <<< "${identity}"
  [ -z "${extra:-}" ] || return 1
  [ "${version}" = message-hub-v2 ] && [ -n "${database}" ] && [ "${schema}" = public ] &&
    [ "${index}" = uni_message_hub_platform_msg_conv ] &&
     { [ "${columns}" = platform,msg_id,conversation_id ] ||
       [ "${columns}" = platform,msg_id,conversation_id,direction ] ||
       [ "${columns}" = platform,account_id,msg_id,conversation_id,direction ] ||
       [ "${columns}" = tenant_id,platform,msg_id,conversation_id ] ||
       [ "${columns}" = tenant_id,platform,msg_id,conversation_id,direction ] ||
       [ "${columns}" = tenant_id,platform,account_id,msg_id,conversation_id,direction ] ||
       [ "${columns}" = group_code,msg_id,conversation_id ] ||
       [ "${columns}" = group_code,msg_id,conversation_id,direction ] ||
       [ "${columns}" = group_code,account_id,msg_id,conversation_id,direction ] ||
       [ "${columns}" = tenant_id,group_code,msg_id,conversation_id ] ||
       [ "${columns}" = tenant_id,group_code,msg_id,conversation_id,direction ] ||
       [ "${columns}" = tenant_id,group_code,account_id,msg_id,conversation_id,direction ]; } &&
    [ "${unique}" = true ] && [ "${valid}" = true ] && [ "${ready}" = true ] &&
    [ "${live}" = true ] && [ "${partial}" = false ] && [ "${expression}" = false ] &&
     [ "${deferrable}" = false ] && [ "${constraint_backed}" = false ] && [ "${access_method}" = btree ] &&
    [ "${key_columns}" = "${index_columns}" ] &&
    [[ "${definition_hash}" =~ ^[0-9a-f]{32}$ ]] &&
    [[ "${unique_definitions_hash}" =~ ^[0-9a-f]{32}$ ]]
}

message_hub_schema_is_compatible() {
  local deployed_identity="$1" current_identity="$2"
  message_hub_schema_is_known "${deployed_identity}" &&
    message_hub_schema_is_known "${current_identity}" &&
    [ "${deployed_identity}" = "${current_identity}" ]
}

message_hub_schema_fingerprint() {
  printf '%s' "$1" | shasum -a 256 | cut -d ' ' -f 1
}

message_hub_schema_read() {
  local ssh_host="$1" query_path="$2"
  ssh -o BatchMode=yes -o ConnectTimeout=15 "${ssh_host}" \
    "docker exec -i mtk-postgres sh -c 'exec psql -XAt -v ON_ERROR_STOP=1 -p 8202 -U \"\$POSTGRES_USER\" -d \"\$POSTGRES_DB\"'" \
    < "${query_path}"
}
