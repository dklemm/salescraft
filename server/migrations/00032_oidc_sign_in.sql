-- Signing in with a workspace's OpenID Connect provider (docs/SPEC.md §4.5, R-4.5.24 to R-4.5.30;
-- docs/proposals/auth.md §3.1; task auth/02): the identities people have at providers, and sessions that
-- remember how they were made.

-- +goose Up

-- A person's identity at a provider: the pair (issuer, subject), unique and stable only within its
-- issuer (OpenID Connect Core 1.0 §2), never the email. Global, like users: a person has one identity
-- per issuer whichever workspaces use it. The subject is at most 255 ASCII characters (Core §2).
CREATE TABLE user_identities (
    issuer     text        NOT NULL CHECK (char_length(issuer) BETWEEN 1 AND 2048),
    subject    text        NOT NULL CHECK (char_length(subject) BETWEEN 1 AND 255),
    user_id    uuid        NOT NULL REFERENCES users (id),
    created_at timestamptz NOT NULL,
    CONSTRAINT user_identities_pkey PRIMARY KEY (issuer, subject),
    CONSTRAINT user_identities_user_issuer UNIQUE (user_id, issuer)
);
GRANT SELECT, INSERT ON user_identities TO crm_app;

-- How a session was made. A provider's session ends 24 hours after sign-in whatever its use
-- (absolute_expires_at); its sliding expiry never passes that end. Password sessions have no such end.
ALTER TABLE sessions
    ADD COLUMN method text NOT NULL DEFAULT 'password' CHECK (method IN ('password', 'oidc')),
    ADD COLUMN absolute_expires_at timestamptz,
    ADD CONSTRAINT sessions_absolute_end CHECK (
        (method = 'oidc') = (absolute_expires_at IS NOT NULL)
        AND (absolute_expires_at IS NULL OR expires_at <= absolute_expires_at));
