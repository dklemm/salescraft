-- People's identities at OpenID Connect providers (docs/SPEC.md §4.5, R-4.5.27): global, like users.
-- The auth package writes them (session.create with a provider, user_identity.link); the oidc package
-- reads them to decide a sign-in.

-- name: GetIdentityUser :one
-- The user an identity is linked to.
SELECT user_id FROM user_identities
WHERE issuer = @issuer AND subject = @subject;

-- name: GetUserIdentityAtIssuer :one
-- The subject a user is linked to at an issuer.
SELECT subject FROM user_identities
WHERE user_id = @user_id AND issuer = @issuer;

-- name: InsertUserIdentity :execrows
-- No row when the identity is linked already (to this user or another: the caller reads which).
INSERT INTO user_identities (issuer, subject, user_id, created_at)
VALUES (@issuer, @subject, @user_id, @now)
ON CONFLICT ON CONSTRAINT user_identities_pkey DO NOTHING;
