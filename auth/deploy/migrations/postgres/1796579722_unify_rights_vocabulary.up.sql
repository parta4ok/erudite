BEGIN;

-- Переименовываем право неограниченных сессий (исправление опечатки) и удаляем
-- устаревшие права: базовые эндпоинты question больше не требуют прав,
-- add_user/delete_user не проверялись ни одним эндпоинтом.
UPDATE auth.users
SET rights = array_remove(
        array_remove(
            array_remove(
                array_remove(
                    array_remove(
                        array_remove(
                            array_replace(rights, 'inifinity_session_start', 'unlimited_sessions'),
                            'view_topic_list'),
                        'start_session'),
                    'complete_session'),
                'view_completed_sessions'),
            'add_user'),
        'delete_user')
WHERE rights && ARRAY['inifinity_session_start', 'view_topic_list', 'start_session',
                      'complete_session', 'view_completed_sessions', 'add_user', 'delete_user'];

COMMIT;
