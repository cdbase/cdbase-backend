-- migrate:up
-- Add allowed_domains field to sso_settings table
ALTER TABLE sso_settings ADD COLUMN IF NOT EXISTS allowed_domains TEXT;

-- Add comment to describe the field format
COMMENT ON COLUMN sso_settings.allowed_domains IS 'Comma-separated list of allowed email domains for SSO (e.g., company.com,example.org). Empty means allow all domains.';

-- migrate:down
-- Remove allowed_domains field from sso_settings table
ALTER TABLE sso_settings DROP COLUMN IF EXISTS allowed_domains;
