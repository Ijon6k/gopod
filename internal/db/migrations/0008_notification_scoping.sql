-- Add granular project/service scoping and delivery health tracking for notification channels.
ALTER TABLE notification_channels ADD COLUMN project_id TEXT NOT NULL DEFAULT '';
ALTER TABLE notification_channels ADD COLUMN service_id TEXT NOT NULL DEFAULT '';
ALTER TABLE notification_channels ADD COLUMN last_error TEXT NOT NULL DEFAULT '';
ALTER TABLE notification_channels ADD COLUMN last_sent_at DATETIME;
