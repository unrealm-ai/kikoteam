-- +goose Up
CREATE TABLE manager_xiaohongshu_dispatches (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 agent_id uuid NOT NULL,
 session_id uuid NOT NULL REFERENCES manager_sessions(id) ON DELETE CASCADE,
 input_id uuid NOT NULL REFERENCES manager_inputs(id) ON DELETE CASCADE,
 turn_id uuid NOT NULL REFERENCES manager_turns(id) ON DELETE CASCADE,
 binding_id uuid NOT NULL REFERENCES platform_xiaohongshu_employee_bindings(id) ON DELETE CASCADE,
 action text NOT NULL CHECK (action IN ('post_comment','publish_note')),
 payload jsonb NOT NULL,
 review text NOT NULL,
 review_hash bytea NOT NULL CHECK (octet_length(review_hash)=32),
 status text NOT NULL DEFAULT 'proposed' CHECK (status IN ('proposed','sending','succeeded','unknown')),
 created_at timestamptz NOT NULL DEFAULT now(),
 claimed_at timestamptz,
 UNIQUE (turn_id,binding_id,action,review_hash)
);

-- +goose Down
DROP TABLE manager_xiaohongshu_dispatches;
