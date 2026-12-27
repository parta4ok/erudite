BEGIN;

DO $$
DECLARE
    dup_uid  INT;
    dup_name INT;
BEGIN
    SELECT count(*) INTO dup_uid FROM (SELECT uid FROM auth.users GROUP BY uid HAVING count(*) > 1) d;
    SELECT count(*) INTO dup_name FROM (SELECT name FROM auth.users GROUP BY name HAVING count(*) > 1) d;
    IF dup_uid + dup_name > 0 THEN
        RAISE EXCEPTION 'auth.users has duplicates: uid=% name=%', dup_uid, dup_name;
    END IF;
END $$;

ALTER TABLE auth.users ADD CONSTRAINT users_uid_key UNIQUE (uid);
ALTER TABLE auth.users ADD CONSTRAINT users_name_key UNIQUE (name);

COMMIT;
