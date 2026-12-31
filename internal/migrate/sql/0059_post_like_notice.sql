-- compat: compatible
CREATE TABLE pwikit_post_like_notice (
    post_id bigint NOT NULL REFERENCES web_forumpost (id) ON DELETE CASCADE,
    user_id bigint NOT NULL REFERENCES web_user (id) ON DELETE CASCADE,
    PRIMARY KEY (post_id, user_id)
);

INSERT INTO pwikit_post_like_notice (post_id, user_id)
SELECT DISTINCT post_id, user_id FROM web_forumpostlike
ON CONFLICT DO NOTHING;
