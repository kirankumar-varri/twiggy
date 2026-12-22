-- Add explicit allergen profile completion tracking and allow WorkOS external identities.
-- Existing eval principals stay unblocked; regular users start uncompleted until they explicitly save allergens (even []).

ALTER TABLE users
    ADD COLUMN IF NOT EXISTS allergen_profile_completed BOOLEAN NOT NULL DEFAULT FALSE;

UPDATE users
SET allergen_profile_completed = TRUE
WHERE kind = 'eval';

ALTER TABLE external_identities
    DROP CONSTRAINT IF EXISTS external_identities_provider_check;

ALTER TABLE external_identities
    ADD CONSTRAINT external_identities_provider_check
    CHECK (provider IN ('google', 'workos'));
