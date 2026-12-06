BEGIN;

-- Удалённые устаревшие права не восстанавливаются: ни один эндпоинт
-- их не проверял (решение зафиксировано в design change'а unify-rights-vocabulary).
UPDATE auth.users
SET rights = array_replace(rights, 'unlimited_sessions', 'inifinity_session_start')
WHERE 'unlimited_sessions' = ANY(rights);

COMMIT;
