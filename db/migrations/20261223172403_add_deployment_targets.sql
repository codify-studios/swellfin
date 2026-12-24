-- Create "deployment_targets" table
CREATE TABLE "deployment_targets" ("id" uuid NOT NULL, "name" character varying NOT NULL, "slug" character varying NOT NULL, "description" character varying NOT NULL DEFAULT '', "provider" character varying NOT NULL, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, "archived_at" timestamptz NULL, "workspace_id" uuid NOT NULL, PRIMARY KEY ("id"), CONSTRAINT "deployment_targets_workspaces_deployment_targets" FOREIGN KEY ("workspace_id") REFERENCES "workspaces" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT);
-- Create index "deploymenttarget_workspace_id_slug" to table: "deployment_targets"
CREATE UNIQUE INDEX "deploymenttarget_workspace_id_slug" ON "deployment_targets" ("workspace_id", "slug");
-- Modify "environments" table
ALTER TABLE "environments" ADD COLUMN "deployment_target_id" uuid NULL, ADD CONSTRAINT "environments_deployment_targets_environments" FOREIGN KEY ("deployment_target_id") REFERENCES "deployment_targets" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT;
-- Create index "environment_deployment_target_id" to table: "environments"
CREATE INDEX "environment_deployment_target_id" ON "environments" ("deployment_target_id");
