-- Users are global (docs/SPEC.md §4.4): no workspace scopes them. Emails are lower-cased by Postgres.

-- name: InsertUserIfNew :one
-- The new user, or no row when a user with this email exists already. password_hash is NULL for a
-- user created by an operator, the hash of the password they chose for one accepting an invite.
INSERT INTO users (id, email, name, password_hash, locale)
VALUES (@id, lower(@email), @name, sqlc.narg(password_hash), @locale)
ON CONFLICT (email) DO NOTHING
RETURNING *;

-- name: GetUserByEmail :one
SELECT * FROM users
WHERE email = lower(@email);

-- name: GetUser :one
SELECT * FROM users
WHERE id = @id;

-- name: SetFirstUserPassword :execrows
-- The first password of a user who had none (an invitee accepting): no row when the user set a
-- password meanwhile. Every one-time password link issued before it stops working.
UPDATE users SET password_hash = @password_hash, password_version = password_version + 1
WHERE id = @id AND password_hash IS NULL;

-- name: SetUserPasswordAtVersion :execrows
-- A new password set with a one-time link issued at this password version; no row when the password
-- changed since the link was issued.
UPDATE users SET password_hash = @password_hash, password_version = password_version + 1
WHERE id = @id AND password_version = @password_version;

-- name: SetUserNameIfBlank :exec
-- A user without a name (created by an operator without --owner-name) takes the one they give.
UPDATE users SET name = @name
WHERE id = @id AND name = '';

-- name: SetUserLocale :one
-- The user's own choice of language for the web app and the emails sent to them.
UPDATE users SET locale = @locale
WHERE id = @id
RETURNING *;
