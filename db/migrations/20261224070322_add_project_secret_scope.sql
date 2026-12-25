-- Drop index "secret_workspace_id_name" from table: "secrets"
DROP INDEX "secret_workspace_id_name";
-- Modify "secrets" table
ALTER TABLE "secrets" ADD CONSTRAINT "secret_scope_exclusive" CHECK ((project_id IS NULL) OR (environment_id IS NULL)), ADD COLUMN "project_id" uuid NULL, ADD CONSTRAINT "secrets_projects_secrets" FOREIGN KEY ("project_id") REFERENCES "projects" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT;
-- Create index "secret_workspace_id_name" to table: "secrets"
CREATE UNIQUE INDEX "secret_workspace_id_name" ON "secrets" ("workspace_id", "name") WHERE ((project_id IS NULL) AND (environment_id IS NULL));
-- Create index "secret_project_id_name" to table: "secrets"
CREATE UNIQUE INDEX "secret_project_id_name" ON "secrets" ("project_id", "name") WHERE (project_id IS NOT NULL);
-- Create index "secret_workspace_id_project_id" to table: "secrets"
CREATE INDEX "secret_workspace_id_project_id" ON "secrets" ("workspace_id", "project_id");
