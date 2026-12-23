-- Create "environments" table
CREATE TABLE "environments" ("id" uuid NOT NULL, "name" character varying NOT NULL, "slug" character varying NOT NULL, "description" character varying NOT NULL DEFAULT '', "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, "archived_at" timestamptz NULL, "project_id" uuid NOT NULL, PRIMARY KEY ("id"), CONSTRAINT "environments_projects_environments" FOREIGN KEY ("project_id") REFERENCES "projects" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT);
-- Create index "environment_project_id_slug" to table: "environments"
CREATE UNIQUE INDEX "environment_project_id_slug" ON "environments" ("project_id", "slug");
