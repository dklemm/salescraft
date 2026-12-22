-- People removed from a workspace that signs in with its OpenID Connect provider (docs/SPEC.md §2,
-- R-4.5.34; docs/proposals/auth.md §3.1; task auth/04). The provider decides who gets in, so a member
-- removed in the CRM would rejoin on their next sign-in: membership.remove blocks them here instead,
-- until membership.unblock or a new invite lets them back in.

-- +goose Up

-- blocked_by is who removed them: NULL when crmd itself did. reason is optional, trimmed.
CREATE TABLE blocked_members (
    workspace_id uuid        NOT NULL REFERENCES workspaces (id),
    user_id      uuid        NOT NULL REFERENCES users (id),
    blocked_by   uuid        REFERENCES users (id),
    blocked_at   timestamptz NOT NULL,
    reason       text        CHECK (reason = btrim(reason) AND char_length(reason) BETWEEN 1 AND 500),
    PRIMARY KEY (workspace_id, user_id)
);
CALL app_enable_tenant_rls('blocked_members');
GRANT SELECT, INSERT, DELETE, UPDATE (blocked_by, blocked_at, reason) ON blocked_members TO crm_app;
