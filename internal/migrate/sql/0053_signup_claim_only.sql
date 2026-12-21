-- compat: breaking
ALTER TABLE web_site ADD COLUMN signup_claim_only boolean NOT NULL DEFAULT false;
