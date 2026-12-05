-- Modify "organizations" table
ALTER TABLE "organizations" ADD COLUMN "pii_redaction" boolean NOT NULL DEFAULT false;
-- The known identity mode of env var redaction becomes the PII redaction setting
UPDATE "organizations" SET "pii_redaction" = true, "env_var_redaction" = NULL WHERE "env_var_redaction"->>'mode' = 'known-identity';
