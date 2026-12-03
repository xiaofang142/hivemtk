WITH named_index AS (
    SELECT index_catalog.*,
           index_relation.relname AS index_name,
           access_method.amname AS access_method,
           COALESCE(string_agg(COALESCE(attribute.attname::text, '<expression>'), ',' ORDER BY key.ordinality), '') AS columns,
           COALESCE(bool_or(constraint_row.condeferrable), false) AS is_deferrable,
           COALESCE(bool_or(constraint_row.oid IS NOT NULL), false) AS is_constraint_backed,
           md5(pg_get_indexdef(index_catalog.indexrelid)) AS definition_hash
    FROM pg_index AS index_catalog
    JOIN pg_class AS table_relation ON table_relation.oid = index_catalog.indrelid
    JOIN pg_namespace AS table_namespace ON table_namespace.oid = table_relation.relnamespace
    JOIN pg_class AS index_relation ON index_relation.oid = index_catalog.indexrelid
    JOIN pg_am AS access_method ON access_method.oid = index_relation.relam
    CROSS JOIN LATERAL unnest(index_catalog.indkey) WITH ORDINALITY AS key(attnum, ordinality)
    LEFT JOIN pg_attribute AS attribute ON attribute.attrelid = table_relation.oid AND attribute.attnum = key.attnum
    LEFT JOIN pg_constraint AS constraint_row ON constraint_row.conindid = index_catalog.indexrelid
    WHERE table_namespace.nspname = 'public'
      AND table_relation.relname = 'message_hub'
      AND index_relation.relname = 'uni_message_hub_platform_msg_conv'
    GROUP BY index_catalog.indexrelid, index_relation.relname, access_method.amname
), unique_schema AS (
    SELECT md5(COALESCE(string_agg(
        index_relation.relname || ':' || md5(pg_get_indexdef(index_catalog.indexrelid)),
        ',' ORDER BY index_relation.relname
    ), '')) AS definitions_hash
    FROM pg_index AS index_catalog
    JOIN pg_class AS table_relation ON table_relation.oid = index_catalog.indrelid
    JOIN pg_class AS index_relation ON index_relation.oid = index_catalog.indexrelid
    JOIN pg_namespace AS table_namespace ON table_namespace.oid = table_relation.relnamespace
    WHERE table_namespace.nspname = 'public'
      AND table_relation.relname = 'message_hub'
      AND index_catalog.indisunique
)
SELECT concat_ws('|',
    'message-hub-v2',
    current_database(),
    'public',
    index_name,
    columns,
    indisunique::text,
    indisvalid::text,
    indisready::text,
    indislive::text,
    (indpred IS NOT NULL)::text,
    (indexprs IS NOT NULL)::text,
    is_deferrable::text,
    is_constraint_backed::text,
    access_method,
    indnkeyatts::text,
    indnatts::text,
    definition_hash,
    unique_schema.definitions_hash
)
FROM named_index
CROSS JOIN unique_schema;
