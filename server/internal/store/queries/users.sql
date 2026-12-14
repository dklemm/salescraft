-- Users are global (docs/SPEC.md §4.4): no workspace scopes them. Emails are lower-cased by Postgres.

-- name: InsertUserIfNew :one
-- The new user, or no row when a user with this email exists already.
INSERT INTO users (id, email, name, locale)
VALUES (@id, lower(@email), @name, @locale)
ON CONFLICT (email) DO NOTHING
RETURNING *;

-- name: GetUserByEmail :one
SELECT * FROM users
WHERE email = lower(@email);
