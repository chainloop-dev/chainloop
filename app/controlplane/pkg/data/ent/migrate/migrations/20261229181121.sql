-- Create "user_identities" table
CREATE TABLE "user_identities" (
  "id" uuid NOT NULL,
  "issuer" character varying NOT NULL,
  "subject" character varying NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
  "user_id" uuid NOT NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "user_identities_users_user" FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON UPDATE NO ACTION ON DELETE CASCADE
);
-- Create index "useridentity_issuer_subject" to table: "user_identities"
CREATE UNIQUE INDEX "useridentity_issuer_subject" ON "user_identities" ("issuer", "subject");
-- Create index "useridentity_user_id_issuer" to table: "user_identities"
CREATE UNIQUE INDEX "useridentity_user_id_issuer" ON "user_identities" ("user_id", "issuer");
