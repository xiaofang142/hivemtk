BEGIN;
SET LOCAL lock_timeout = '5s';
SET LOCAL statement_timeout = '60s';
LOCK TABLE public.message_hub IN ACCESS EXCLUSIVE MODE;

DO $rollback$
DECLARE
    current_columns text[];
    index_usable boolean;
BEGIN
    SELECT array_agg(attribute.attname::text ORDER BY key.ordinality),
           bool_and(index.indisunique AND index.indisvalid AND index.indisready
                    AND index.indislive AND index.indimmediate AND access_method.amname = 'btree'
                    AND identity_constraint.oid IS NULL
                    AND index.indpred IS NULL AND index.indexprs IS NULL
                    AND index.indnkeyatts = index.indnatts)
    INTO current_columns, index_usable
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
      AND index.indexrelid = to_regclass('public.uni_message_hub_platform_msg_conv');

    IF index_usable IS DISTINCT FROM true OR
       (current_columns IS DISTINCT FROM ARRAY['tenant_id','group_code','account_id','msg_id','conversation_id','direction']::text[] AND
        current_columns IS DISTINCT FROM ARRAY['tenant_id','group_code','msg_id','conversation_id','direction']::text[]) THEN
        RAISE EXCEPTION 'legacy rollback blocked: unexpected message identity index';
    END IF;

    IF EXISTS (
        SELECT 1
        FROM public.message_hub
        WHERE tenant_id IS NOT NULL AND group_code IS NOT NULL AND msg_id IS NOT NULL
          AND conversation_id IS NOT NULL AND direction IS NOT NULL
        GROUP BY tenant_id, group_code, msg_id, conversation_id, direction
        HAVING count(*) > 1
    ) THEN
        RAISE EXCEPTION 'legacy rollback blocked: duplicate legacy message identities exist';
    END IF;

    IF current_columns = ARRAY['tenant_id','group_code','account_id','msg_id','conversation_id','direction']::text[] THEN
        CREATE UNIQUE INDEX uni_message_hub_legacy_rollback
            ON public.message_hub (tenant_id, group_code, msg_id, conversation_id, direction);
        DROP INDEX public.uni_message_hub_platform_msg_conv;
        ALTER INDEX public.uni_message_hub_legacy_rollback RENAME TO uni_message_hub_platform_msg_conv;
    END IF;
END;
$rollback$;

COMMIT;
