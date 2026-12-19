-- compat: breaking
CREATE TABLE pwikit_account_deletion (
    user_id bigint PRIMARY KEY REFERENCES web_user (id) ON DELETE CASCADE,
    username citext UNIQUE,
    deleted_at timestamptz NOT NULL,
    purge_after timestamptz NOT NULL,
    purged_at timestamptz,
    email text NOT NULL DEFAULT '',
    password text NOT NULL DEFAULT '',
    saved jsonb NOT NULL DEFAULT '{}'
);

CREATE INDEX pwikit_account_deletion_purge ON pwikit_account_deletion (purge_after) WHERE purged_at IS NULL;
