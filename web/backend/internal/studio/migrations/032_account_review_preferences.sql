CREATE TABLE account_review_preferences (
 owner_id text PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
 power_user boolean NOT NULL
);
