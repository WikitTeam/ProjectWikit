-- compat: breaking
CREATE TABLE pwikit_username_lock (
    username citext PRIMARY KEY,
    reason text NOT NULL DEFAULT '',
    requested_by bigint REFERENCES web_user (id) ON DELETE SET NULL,
    requested_at timestamptz NOT NULL,
    locked_by bigint REFERENCES web_user (id) ON DELETE SET NULL,
    locked_at timestamptz
);
