-- migrate:up

-- System settings table for global configuration (workspace ID, etc.)
CREATE TABLE IF NOT EXISTS system_settings (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT now(),
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT now()
);

-- Insert default workspace ID
INSERT INTO system_settings (key, value)
VALUES ('workspace_id', gen_random_uuid()::text)
ON CONFLICT (key) DO NOTHING;

-- Licenses table: stores license keys
CREATE TABLE IF NOT EXISTS licenses (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    license_key TEXT NOT NULL,
    plan TEXT NOT NULL CHECK (plan IN ('FREE', 'PRO', 'ENTERPRISE')),
    org_name TEXT,
    seats INTEGER DEFAULT -1,
    max_environments INTEGER DEFAULT -1,
    max_databases INTEGER DEFAULT -1,
    workspace_id TEXT,
    trialing BOOLEAN DEFAULT false,
    issued_at TIMESTAMP WITH TIME ZONE,
    expires_at TIMESTAMP WITH TIME ZONE,
    is_active BOOLEAN DEFAULT true,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT now(),
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_licenses_is_active ON licenses (is_active) WHERE is_active = true;

-- Branding settings for enterprise whitelabeling
CREATE TABLE IF NOT EXISTS branding_settings (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    logo_url TEXT,
    app_name TEXT DEFAULT 'DB Flow',
    primary_color TEXT DEFAULT '#3b82f6',
    favicon_url TEXT,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT now(),
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT now()
);

-- Insert default branding settings
INSERT INTO branding_settings (app_name, primary_color)
VALUES ('DB Flow', '#3b82f6');

-- migrate:down

DROP TABLE IF EXISTS branding_settings;
DROP TABLE IF EXISTS licenses;
DROP TABLE IF EXISTS system_settings;
