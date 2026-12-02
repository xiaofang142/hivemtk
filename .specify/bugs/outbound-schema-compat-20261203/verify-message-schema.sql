BEGIN READ ONLY;
SET LOCAL statement_timeout = '10s';

SELECT index.indisunique AS is_unique, index.indisvalid AS is_valid,
       index.indisready AS is_ready, index.indpred IS NULL AS is_unconditional,
       index.indexprs IS NULL AS has_no_expressions,
       index.indnkeyatts = index.indnatts AS has_no_include_columns,
       array_agg(attribute.attname::text ORDER BY key.ordinality) AS identity_columns
FROM pg_index AS index
CROSS JOIN LATERAL unnest(index.indkey) WITH ORDINALITY AS key(attnum, ordinality)
JOIN pg_attribute AS attribute
  ON attribute.attrelid = index.indrelid AND attribute.attnum = key.attnum
WHERE index.indrelid = 'public.message_hub'::regclass
  AND index.indexrelid = to_regclass('public.uni_message_hub_platform_msg_conv')
GROUP BY index.indexrelid, index.indisunique, index.indisvalid, index.indisready,
         (index.indpred IS NULL), (index.indexprs IS NULL), index.indnkeyatts, index.indnatts;

SELECT count(*) AS message_rows FROM public.message_hub;

SELECT count(*) AS legacy_duplicate_groups
FROM (
    SELECT 1 FROM public.message_hub
    WHERE tenant_id IS NOT NULL AND platform IS NOT NULL AND msg_id IS NOT NULL
      AND conversation_id IS NOT NULL AND direction IS NOT NULL
    GROUP BY tenant_id, platform, msg_id, conversation_id, direction
    HAVING count(*) > 1
) AS duplicates;

SELECT count(*) AS account_duplicate_groups
FROM (
    SELECT 1 FROM public.message_hub
    WHERE tenant_id IS NOT NULL AND platform IS NOT NULL AND account_id IS NOT NULL
      AND msg_id IS NOT NULL AND conversation_id IS NOT NULL AND direction IS NOT NULL
    GROUP BY tenant_id, platform, account_id, msg_id, conversation_id, direction
    HAVING count(*) > 1
) AS duplicates;

COMMIT;
