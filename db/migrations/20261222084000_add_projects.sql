-- Create "projects" table
CREATE TABLE "projects" ("id" uuid NOT NULL, "name" character varying NOT NULL, "slug" character varying NOT NULL, "description" character varying NOT NULL DEFAULT '', "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, "workspace_id" uuid NOT NULL, PRIMARY KEY ("id"), CONSTRAINT "projects_workspaces_projects" FOREIGN KEY ("workspace_id") REFERENCES "workspaces" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION);
-- Create index "project_workspace_id_slug" to table: "projects"
CREATE UNIQUE INDEX "project_workspace_id_slug" ON "projects" ("workspace_id", "slug");
