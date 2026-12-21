-- compat: breaking
ALTER TABLE pwikit_poll ADD COLUMN present boolean NOT NULL DEFAULT true;
