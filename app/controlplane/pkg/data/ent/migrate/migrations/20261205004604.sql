-- Modify "organizations" table
ALTER TABLE "organizations" ADD COLUMN "pii_redaction" boolean NOT NULL DEFAULT false;
-- The known identity mode of env var redaction becomes the PII redaction setting
UPDATE "organizations" SET "pii_redaction" = true, "env_var_redaction" = NULL WHERE "env_var_redaction"->>'mode' = 'known-identity';
-- The env_var_redaction column now stores only the names of the custom mode, as a list
UPDATE "organizations" SET "env_var_redaction" = "env_var_redaction"->'env_vars' WHERE "env_var_redaction"->>'mode' = 'custom';
UPDATE "organizations" SET "env_var_redaction" = NULL WHERE jsonb_typeof("env_var_redaction") = 'object';
