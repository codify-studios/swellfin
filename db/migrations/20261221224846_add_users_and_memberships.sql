-- Create "users" table
CREATE TABLE "users" ("id" uuid NOT NULL, "email" character varying NOT NULL, "display_name" character varying NOT NULL, "password_hash" character varying NOT NULL, "is_active" boolean NOT NULL DEFAULT true, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "users_email_key" to table: "users"
CREATE UNIQUE INDEX "users_email_key" ON "users" ("email");
-- Create "workspace_memberships" table
CREATE TABLE "workspace_memberships" ("id" uuid NOT NULL, "role" character varying NOT NULL DEFAULT 'member', "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, "user_id" uuid NOT NULL, "workspace_id" uuid NOT NULL, PRIMARY KEY ("id"), CONSTRAINT "workspace_memberships_users_memberships" FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION, CONSTRAINT "workspace_memberships_workspaces_memberships" FOREIGN KEY ("workspace_id") REFERENCES "workspaces" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION);
-- Create index "workspacemembership_user_id" to table: "workspace_memberships"
CREATE INDEX "workspacemembership_user_id" ON "workspace_memberships" ("user_id");
-- Create index "workspacemembership_workspace_id_user_id" to table: "workspace_memberships"
CREATE UNIQUE INDEX "workspacemembership_workspace_id_user_id" ON "workspace_memberships" ("workspace_id", "user_id");
