-- atlas:txmode none

-- Create "workflow_run_events" table
CREATE TABLE "workflow_run_events" (
  "id" uuid NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
  "source" character varying NOT NULL,
  "type" character varying NOT NULL,
  "key" character varying NOT NULL,
  "status" character varying NOT NULL,
  "message" text NULL,
  "attributes" jsonb NULL,
  "workflow_run_id" uuid NOT NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "workflow_run_events_workflow_runs_events" FOREIGN KEY ("workflow_run_id") REFERENCES "workflow_runs" ("id") ON UPDATE NO ACTION ON DELETE CASCADE
);
-- Create index "workflowrunevent_created_at" to table: "workflow_run_events"
CREATE INDEX CONCURRENTLY "workflowrunevent_created_at" ON "workflow_run_events" ("created_at");
-- Create index "workflowrunevent_workflow_run_id_created_at" to table: "workflow_run_events"
CREATE INDEX CONCURRENTLY "workflowrunevent_workflow_run_id_created_at" ON "workflow_run_events" ("workflow_run_id", "created_at");
