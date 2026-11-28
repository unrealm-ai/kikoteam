-- +goose Up
ALTER TABLE platform_email_challenges
 ADD COLUMN sent_at timestamptz,
 ADD COLUMN send_retry_at timestamptz;

-- +goose Down
ALTER TABLE platform_email_challenges
 DROP COLUMN send_retry_at,
 DROP COLUMN sent_at;
