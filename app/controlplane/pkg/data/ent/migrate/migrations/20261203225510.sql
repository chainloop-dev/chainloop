-- Modify "workflow_run_events" table
ALTER TABLE "workflow_run_events" ADD COLUMN "progress" jsonb NULL;
