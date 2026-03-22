-- migrate:up
-- Create SSO settings table
CREATE TABLE IF NOT EXISTS sso_settings (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    provider VARCHAR(50) NOT NULL UNIQUE, -- 'google', 'github', etc.
    enabled BOOLEAN NOT NULL DEFAULT false,
    client_id TEXT,
    client_secret TEXT,
    redirect_uri TEXT,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT NOW()
);

-- Add Google ID column to users table for SSO account linking
ALTER TABLE users ADD COLUMN IF NOT EXISTS google_id TEXT UNIQUE;

-- Create index for faster Google ID lookups
CREATE INDEX IF NOT EXISTS idx_users_google_id ON users(google_id);

-- Insert default Google SSO settings (disabled)
INSERT INTO sso_settings (provider, enabled) VALUES ('google', false)
ON CONFLICT (provider) DO NOTHING;

-- Create table for SSO account linking (for future expansion)
CREATE TABLE IF NOT EXISTS user_sso_accounts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    provider VARCHAR(50) NOT NULL,
    provider_user_id TEXT NOT NULL,
    provider_data JSONB,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT NOW(),
    UNIQUE(provider, provider_user_id)
);

-- Create index for faster SSO account lookups
CREATE INDEX IF NOT EXISTS idx_user_sso_accounts_user_id ON user_sso_accounts(user_id);
CREATE INDEX IF NOT EXISTS idx_user_sso_accounts_provider ON user_sso_accounts(provider, provider_user_id);

-- migrate:down
-- Drop indexes
DROP INDEX IF EXISTS idx_user_sso_accounts_provider;
DROP INDEX IF EXISTS idx_user_sso_accounts_user_id;

-- Drop SSO account linking table
DROP TABLE IF EXISTS user_sso_accounts;

-- Remove default Google SSO settings
DELETE FROM sso_settings WHERE provider = 'google';

-- Drop Google ID column and index from users table
DROP INDEX IF EXISTS idx_users_google_id;
ALTER TABLE users DROP COLUMN IF EXISTS google_id;

-- Drop SSO settings table
DROP TABLE IF EXISTS sso_settings;
