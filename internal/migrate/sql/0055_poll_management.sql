-- compat: breaking
ALTER TABLE pwikit_poll ADD COLUMN voters text NOT NULL DEFAULT 'hidden';
UPDATE pwikit_poll SET voters = 'shown' WHERE show_voters;
ALTER TABLE pwikit_poll DROP COLUMN show_voters;
ALTER TABLE pwikit_poll ADD COLUMN managed boolean NOT NULL DEFAULT false;

INSERT INTO auth_permission (id, name, content_type_id, codename)
SELECT (SELECT max(id) FROM auth_permission) + 1, '', content.id, 'manage_polls'
FROM django_content_type content
WHERE content.app_label = 'web' AND content.model = 'roles'
  AND NOT EXISTS (SELECT 1 FROM auth_permission p WHERE p.codename = 'manage_polls');

SELECT setval(pg_get_serial_sequence('auth_permission', 'id'), (SELECT max(id) FROM auth_permission));

INSERT INTO web_role_permissions (role_id, permission_id)
SELECT held.role_id, added.id
FROM web_role_permissions held
JOIN auth_permission manage ON manage.id = held.permission_id AND manage.codename = 'manage_site'
CROSS JOIN auth_permission added
WHERE added.codename = 'manage_polls'
  AND NOT EXISTS (
      SELECT 1 FROM web_role_permissions have
      WHERE have.role_id = held.role_id AND have.permission_id = added.id);
