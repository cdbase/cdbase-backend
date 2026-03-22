-- migrate:up
-- Create slack_settings table for notification configuration
CREATE TABLE IF NOT EXISTS slack_settings (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  webhook_url TEXT,
  enabled BOOLEAN DEFAULT false,
  notification_types TEXT DEFAULT '["create_migration", "approve_migration", "apply_migration"]', -- JSON array
  created_at TIMESTAMP WITH TIME ZONE DEFAULT now(),
  updated_at TIMESTAMP WITH TIME ZONE DEFAULT now()
);

-- Create trigger to update updated_at column
CREATE TRIGGER update_slack_settings_updated_at 
  BEFORE UPDATE ON slack_settings 
  FOR EACH ROW 
  EXECUTE FUNCTION update_updated_at_column();

-- migrate:down
-- Drop trigger and table
DROP TRIGGER IF EXISTS update_slack_settings_updated_at ON slack_settings;
DROP TABLE IF EXISTS slack_settings;
