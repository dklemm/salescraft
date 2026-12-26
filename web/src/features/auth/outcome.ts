// What the provider's callback sends the browser back with (docs/SPEC.md R-4.5.28): `?error=<code>` on
// `/login` or `/settings/sign-in`, and `?linked=1` after a link. Both pages read it once and say it in
// the person's language.
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';

/** The codes the callback sends back, each with its message's key in the auth catalogue. */
const MESSAGES = {
  oidc_not_allowed: 'callback.notAllowed',
  oidc_blocked: 'callback.blocked',
  oidc_invite_link_needed: 'callback.inviteLinkNeeded',
  oidc_failed: 'callback.failed',
  oidc_unavailable: 'callback.unavailable',
  password_mode: 'callback.passwordMode',
  too_many_attempts: 'login.tooManyAttempts',
  invite_not_found: 'invite.notFound',
  invite_accepted: 'invite.accepted',
  invite_revoked: 'invite.revoked',
  invite_expired: 'invite.expired',
  already_member: 'invite.alreadyMember',
  identity_taken: 'callback.identityTaken',
  identity_already_linked: 'callback.identityAlreadyLinked',
} as const;

export type CallbackCode = keyof typeof MESSAGES;
export const CALLBACK_CODES = Object.keys(MESSAGES) as readonly CallbackCode[];

/**
 * Reads `?error=` and `?linked=1` once, then drops the query from the address bar (as useLinkToken does
 * the fragment), so a reload or a shared address does not show an old outcome again.
 */
export function useOutcome(): { error: string | null; linked: boolean } {
  const [outcome] = useState(() => {
    const params = new URLSearchParams(window.location.search);
    return { error: params.get('error'), linked: params.get('linked') === '1' };
  });
  useEffect(() => {
    if (window.location.search !== '') {
      window.history.replaceState(null, '', window.location.pathname + window.location.hash);
    }
  }, []);
  return outcome;
}

/** The message for a callback's code; a code this app does not know (a newer server's) gets a general one. */
export function useCallbackText(): (code: string) => string {
  const { t } = useTranslation('auth');
  return (code) => {
    const key = Object.hasOwn(MESSAGES, code) ? MESSAGES[code as CallbackCode] : 'callback.other';
    // The workspace's address stands for it: the page before sign-in does not know its name.
    return t(key, { workspace: window.location.host });
  };
}
