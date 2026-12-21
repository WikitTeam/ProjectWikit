-- compat: breaking
ALTER TABLE web_site ADD COLUMN polls_by_members boolean NOT NULL DEFAULT true;
ALTER TABLE pwikit_poll ADD COLUMN approved boolean NOT NULL DEFAULT true;
