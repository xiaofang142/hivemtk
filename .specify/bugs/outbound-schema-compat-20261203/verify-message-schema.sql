BEGIN READ ONLY;
SET LOCAL statement_timeout = '10s';

SELECT index.indisunique AS is_unique, index.indisvalid AS is_valid,
       index.indisready AS is_ready, index.indpred IS NULL AS is_unconditional,
       index.indexprs IS NULL AS has_no_expressions,
       index.indnkeyatts = index.indnatts AS has_no_include_columns,
       index.indislive AS is_live, index.indimmediate AS is_immediate,
       access_method.amname = 'btree' AS is_btree,
       bool_and(identity_constraint.oid IS NULL) AS has_no_owning_constraint,
       array_agg(attribute.attname::text ORDER BY key.ordinality) AS identity_columns
FROM pg_index AS index
JOIN pg_class AS index_relation ON index_relation.oid = index.indexrelid
JOIN pg_am AS access_method ON access_method.oid = index_relation.relam
LEFT JOIN pg_constraint AS identity_constraint
  ON identity_constraint.conrelid = index.indrelid AND identity_constraint.conindid = index.indexrelid
  AND identity_constraint.contype IN ('p', 'u', 'x')
CROSS JOIN LATERAL unnest(index.indkey) WITH ORDINALITY AS key(attnum, ordinality)
JOIN pg_attribute AS attribute
  ON attribute.attrelid = index.indrelid AND attribute.attnum = key.attnum
WHERE index.indrelid = 'public.message_hub'::regclass
  AND index.indexrelid = to_regclass('public.uni_message_hub_platform_msg_conv')
GROUP BY index.indexrelid, index.indisunique, index.indisvalid, index.indisready,
         index.indislive, index.indimmediate, access_method.amname,
         (index.indpred IS NULL), (index.indexprs IS NULL), index.indnkeyatts, index.indnatts;

SELECT count(*) AS message_rows FROM public.message_hub;

SELECT count(*) AS legacy_duplicate_groups
FROM (
    SELECT 1 FROM public.message_hub
    WHERE tenant_id IS NOT NULL AND group_code IS NOT NULL AND msg_id IS NOT NULL
      AND conversation_id IS NOT NULL AND direction IS NOT NULL
    GROUP BY tenant_id, group_code, msg_id, conversation_id, direction
    HAVING count(*) > 1
) AS duplicates;

SELECT count(*) AS account_duplicate_groups
FROM (
    SELECT 1 FROM public.message_hub
    WHERE tenant_id IS NOT NULL AND group_code IS NOT NULL AND account_id IS NOT NULL
      AND msg_id IS NOT NULL AND conversation_id IS NOT NULL AND direction IS NOT NULL
    GROUP BY tenant_id, group_code, account_id, msg_id, conversation_id, direction
    HAVING count(*) > 1
) AS duplicates;

COMMIT;
