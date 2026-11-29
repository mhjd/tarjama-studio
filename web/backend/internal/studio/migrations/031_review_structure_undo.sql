CREATE TABLE review_structure_undo (
 project_id text PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
 token text NOT NULL,
 project_version bigint NOT NULL,
 generation bigint NOT NULL,
 delta jsonb NOT NULL,
 expires_at timestamptz NOT NULL DEFAULT (now()+interval '30 minutes')
);
