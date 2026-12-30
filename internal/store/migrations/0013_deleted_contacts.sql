-- The ids that must go again after an older backup is restored: contacts that were deleted, and
-- those that were merged into them, which are still contacts of their own there. See scripts/backup.sh.
CREATE VIEW deleted_contacts AS
    SELECT subject AS id FROM log WHERE action = 'contact_deleted'
    UNION
    SELECT c ->> 'before' FROM log m CROSS JOIN LATERAL jsonb_array_elements(m.changes) c
    WHERE m.action = 'contact_merged' AND c ->> 'field' = 'merged'
        AND EXISTS (SELECT FROM log d WHERE d.action = 'contact_deleted' AND d.subject = m.subject);
