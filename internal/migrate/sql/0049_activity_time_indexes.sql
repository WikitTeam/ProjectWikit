-- compat: compatible
CREATE INDEX IF NOT EXISTS pwikit_articlelogentry_created_idx ON web_articlelogentry (created_at DESC);
CREATE INDEX IF NOT EXISTS pwikit_forumpost_created_idx ON web_forumpost (created_at DESC);
