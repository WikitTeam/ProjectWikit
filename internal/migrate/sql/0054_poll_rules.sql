-- compat: breaking
ALTER TABLE pwikit_poll ADD COLUMN opens_at timestamptz;
ALTER TABLE pwikit_poll ADD COLUMN role_ids bigint[] NOT NULL DEFAULT '{}';
