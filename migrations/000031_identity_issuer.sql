ALTER TABLE user_identities ADD COLUMN issuer TEXT NOT NULL DEFAULT '';

DROP INDEX user_identities_provider_subject_uidx;
CREATE UNIQUE INDEX user_identities_provider_issuer_subject_uidx ON user_identities (provider, issuer, subject);
