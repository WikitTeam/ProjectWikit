-- compat: breaking
INSERT INTO auth_permission (id, name, content_type_id, codename)
SELECT (SELECT max(id) FROM auth_permission) + 1, '', content.id, 'manage_pages'
FROM django_content_type content
WHERE content.app_label = 'web' AND content.model = 'roles'
  AND NOT EXISTS (SELECT 1 FROM auth_permission p WHERE p.codename = 'manage_pages');

SELECT setval(pg_get_serial_sequence('auth_permission', 'id'), (SELECT max(id) FROM auth_permission));

INSERT INTO web_role_permissions (role_id, permission_id)
SELECT held.role_id, added.id
FROM web_role_permissions held
JOIN auth_permission manage ON manage.id = held.permission_id AND manage.codename = 'manage_site'
CROSS JOIN auth_permission added
WHERE added.codename = 'manage_pages'
  AND NOT EXISTS (
      SELECT 1 FROM web_role_permissions have
      WHERE have.role_id = held.role_id AND have.permission_id = added.id);
