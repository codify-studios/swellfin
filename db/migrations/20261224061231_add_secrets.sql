-- Create "secrets" table
CREATE TABLE "secrets" ("id" uuid NOT NULL, "name" character varying NOT NULL, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, "disabled_at" timestamptz NULL, "environment_id" uuid NULL, "workspace_id" uuid NOT NULL, PRIMARY KEY ("id"), CONSTRAINT "secrets_environments_secrets" FOREIGN KEY ("environment_id") REFERENCES "environments" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT, CONSTRAINT "secrets_workspaces_secrets" FOREIGN KEY ("workspace_id") REFERENCES "workspaces" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT, CONSTRAINT "secret_name_format" CHECK ((name)::text ~ '^[A-Z_][A-Z0-9_]{0,127}$'::text));
-- Create index "secret_environment_id_name" to table: "secrets"
CREATE UNIQUE INDEX "secret_environment_id_name" ON "secrets" ("environment_id", "name") WHERE (environment_id IS NOT NULL);
-- Create index "secret_workspace_id_environment_id" to table: "secrets"
CREATE INDEX "secret_workspace_id_environment_id" ON "secrets" ("workspace_id", "environment_id");
-- Create index "secret_workspace_id_name" to table: "secrets"
CREATE UNIQUE INDEX "secret_workspace_id_name" ON "secrets" ("workspace_id", "name") WHERE (environment_id IS NULL);
-- Create "secret_versions" table
CREATE TABLE "secret_versions" ("id" uuid NOT NULL, "version" bigint NOT NULL, "format_version" bigint NOT NULL, "algorithm" character varying NOT NULL, "ciphertext" bytea NOT NULL, "key_provider" character varying NOT NULL, "key_id" character varying NOT NULL, "key_version" bigint NOT NULL, "wrapped_key" bytea NOT NULL, "created_at" timestamptz NOT NULL, "rewrapped_at" timestamptz NULL, "secret_id" uuid NOT NULL, PRIMARY KEY ("id"), CONSTRAINT "secret_versions_secrets_versions" FOREIGN KEY ("secret_id") REFERENCES "secrets" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT, CONSTRAINT "secret_ciphertext_size" CHECK ((octet_length(ciphertext) >= 28) AND (octet_length(ciphertext) <= 65564)), CONSTRAINT "secret_format_version_positive" CHECK (format_version > 0), CONSTRAINT "secret_key_version_range" CHECK ((key_version >= 1) AND (key_version <= '4294967295'::bigint)), CONSTRAINT "secret_version_positive" CHECK (version > 0), CONSTRAINT "secret_wrapped_key_size" CHECK ((octet_length(wrapped_key) >= 1) AND (octet_length(wrapped_key) <= 16384)));
-- Create index "secretversion_key_provider_key_id_key_version" to table: "secret_versions"
CREATE INDEX "secretversion_key_provider_key_id_key_version" ON "secret_versions" ("key_provider", "key_id", "key_version");
-- Create index "secretversion_secret_id_version" to table: "secret_versions"
CREATE UNIQUE INDEX "secretversion_secret_id_version" ON "secret_versions" ("secret_id", "version");
