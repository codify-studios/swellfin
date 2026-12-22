-- Create "workspaces" table
CREATE TABLE "workspaces" ("id" uuid NOT NULL, "name" character varying NOT NULL, "slug" character varying NOT NULL, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "workspaces_slug_key" to table: "workspaces"
CREATE UNIQUE INDEX "workspaces_slug_key" ON "workspaces" ("slug");
