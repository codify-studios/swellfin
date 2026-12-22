-- Create "audit_events" table
CREATE TABLE "audit_events" ("id" uuid NOT NULL, "workspace_id" uuid NULL, "actor_type" character varying NOT NULL, "actor_id" uuid NULL, "action" character varying NOT NULL, "resource_type" character varying NOT NULL, "resource_id" uuid NULL, "outcome" character varying NOT NULL, "request_id" uuid NULL, "created_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "auditevent_workspace_id_created_at_id" to table: "audit_events"
CREATE INDEX "auditevent_workspace_id_created_at_id" ON "audit_events" ("workspace_id", "created_at", "id");
