INSERT INTO audit_events (action, resource_type, resource_id, metadata)
SELECT 'user.username_renamed', 'user', id::text,
       jsonb_build_object('old_username', username, 'new_username', left(replace(username, '@', '-'), 51) || '-' || right(replace(id::text, '-', ''), 12))
FROM users
WHERE strpos(username, '@') > 0;

UPDATE users
SET username = left(replace(username, '@', '-'), 51) || '-' || right(replace(id::text, '-', ''), 12), updated_at = now()
WHERE strpos(username, '@') > 0;

ALTER TABLE users ADD CONSTRAINT users_username_no_at CHECK (strpos(username, '@') = 0);
