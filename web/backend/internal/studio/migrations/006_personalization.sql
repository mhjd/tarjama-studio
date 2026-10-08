CREATE TABLE user_instructions (
    owner_id text PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    cleanup text NOT NULL DEFAULT '' CHECK (octet_length(cleanup) <= 8000),
    translate text NOT NULL DEFAULT '' CHECK (octet_length(translate) <= 8000)
);
