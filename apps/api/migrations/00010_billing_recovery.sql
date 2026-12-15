-- +goose Up
CREATE TABLE billing_jobs (
    user_id uuid PRIMARY KEY REFERENCES users ON DELETE CASCADE,
    owner uuid,
    lease_until timestamptz,
    pending boolean NOT NULL DEFAULT false,
    attempt uuid NOT NULL DEFAULT gen_random_uuid(),
    started_at timestamptz,
    retry_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO billing_jobs(user_id) SELECT user_id FROM billing_accounts;
CREATE INDEX billing_jobs_due ON billing_jobs(retry_at);

CREATE TABLE billing_events (
    event_id text PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users ON DELETE CASCADE,
    processed_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX billing_events_age ON billing_events(processed_at);

-- +goose Down
DROP TABLE billing_events;
DROP TABLE billing_jobs;
