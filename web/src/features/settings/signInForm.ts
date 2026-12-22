// Settings › Sign-in's reads and writes (docs/SPEC.md R-4.5.19, R-4.5.23, R-4.5.31, R-5.1.28) and the
// pure pieces of its form: the allowed domains as one line of text, and whether the form changed
// anything. The server checks and normalises everything; these only shape what is sent.
import { useQuery } from '@tanstack/react-query';

import { useCommand } from '../../api/catalogue';
import { call, type Schemas } from '../../api/client';
import { useApi } from '../../api/context';
import { keys, sameAccess } from '../../api/queries';
import { authKeys } from '../auth/api';

export type SignInSettings = Schemas['SignInSettings'];
export type Provider = Schemas['SignInProvider'];
export type Access = Schemas['Access'];

export const SIGN_IN_PATH = '/settings/sign-in';

export const signInKeys = { settings: ['sign-in-settings'] as const };

/** What a provider or mode change changes: these settings, how the workspace signs in, and Me (its version). */
const changes = [signInKeys.settings, authKeys.methods, keys.me] as const;

export function useSignInSettings() {
  const api = useApi();
  return useQuery({
    queryKey: signInKeys.settings,
    queryFn: () => call(api.GET('/v1/settings/sign-in')),
  });
}

export function useSetProvider() {
  return useCommand('/v1/commands/oidc_provider.set', changes);
}

export function useSetSignInMode() {
  return useCommand('/v1/commands/workspace.set_sign_in_mode', changes);
}

/**
 * The domains typed in one field, separated by commas, semicolons or spaces: each once, in the order
 * typed, blanks dropped. Case and the rest are the server's to check (R-4.5.19).
 */
export function domainsFrom(text: string): string[] {
  return [...new Set(text.split(/[\s,;]+/u).filter((d) => d !== ''))];
}

/** The domains as the field shows them. */
export function domainsText(domains: readonly string[]): string {
  return domains.join(', ');
}

/** The longest name for the provider's button the server takes (R-4.5.19, SetProviderInput). */
export const DISPLAY_NAME_MAX = 60;

/** The provider form's values. The secret is never read back: empty keeps the stored one. */
export interface ProviderForm {
  displayName: string;
  issuer: string;
  clientId: string;
  clientSecret: string;
  domains: string;
  newcomers: Access;
}

/** The form for a provider, or an empty one; newcomers get no lines unless chosen (R-4.5.18). */
export function formOf(provider: Provider | undefined): ProviderForm {
  return {
    displayName: provider?.displayName ?? '',
    issuer: provider?.issuer ?? '',
    clientId: provider?.clientId ?? '',
    clientSecret: '',
    domains: domainsText(provider?.allowedDomains ?? []),
    newcomers: provider?.newcomerAccess ?? { allLines: false, businessLines: [] },
  };
}

/** `oidc_provider.set`'s input for the form: the whole provider, the secret only when one was typed. */
export function providerInput(form: ProviderForm): Schemas['SetProviderInput'] {
  return {
    displayName: form.displayName,
    issuer: form.issuer,
    clientId: form.clientId,
    ...(form.clientSecret !== '' && { clientSecret: form.clientSecret }),
    allowedDomains: domainsFrom(form.domains),
    newcomerAccess: form.newcomers.allLines
      ? { allLines: true }
      : { allLines: false, businessLines: form.newcomers.businessLines },
  };
}

/** Whether saving the form would change the provider (always, when there is none yet). */
export function changed(form: ProviderForm, provider: Provider | undefined): boolean {
  if (provider === undefined) return true;
  const saved = formOf(provider);
  return (
    form.displayName !== saved.displayName ||
    form.issuer !== saved.issuer ||
    form.clientId !== saved.clientId ||
    form.clientSecret !== '' ||
    domainsText(domainsFrom(form.domains)) !== saved.domains ||
    !sameAccess(form.newcomers, saved.newcomers)
  );
}

/** What the stored secret is: none, stored, or stored but no longer opening under the server's key. */
export function secretState(provider: Provider | undefined): 'none' | 'stored' | 'enterAgain' {
  if (!provider?.hasClientSecret) return 'none';
  return provider.secretReadable ? 'stored' : 'enterAgain';
}
