-- compat: breaking
CREATE TABLE pwikit_category_author_grant (
    category_id bigint NOT NULL REFERENCES web_category (id) ON DELETE CASCADE,
    codename    text   NOT NULL,
    PRIMARY KEY (category_id, codename)
);
