-- The ids that must go again after an older backup is restored: contacts that were deleted, and
-- those that were merged into them, also over several steps, which are still contacts of their own
-- there. See scripts/backup.sh.
CREATE VIEW deleted_contacts AS
    WITH RECURSIVE gone (id) AS (
        SELECT subject FROM log WHERE action = 'contact_deleted'
        UNION
        SELECT c ->> 'before' FROM gone JOIN log m ON m.action IN ('contact_merged', 'contact_deleted') AND m.subject = gone.id
            CROSS JOIN LATERAL jsonb_array_elements(m.changes) c
        WHERE c ->> 'field' = 'merged'
    )
    SELECT id FROM gone;
