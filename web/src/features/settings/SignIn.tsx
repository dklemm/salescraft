// Settings › Sign-in (`/settings/sign-in`, docs/SPEC.md R-5.1.28; R-4.5.18 to R-4.5.31), for owners and
// admins: how the workspace signs in, the provider form (with the redirect URI to copy, a write-only
// secret, the allowed domains and the newcomers' lines), "Save and check", which saves and then links
// the reader's identity at the provider, and, for owners, the switch between passwords and the
// provider, whose confirmation says what will happen before anything does (§5.1).
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useAllBusinessLines } from '../../api/queries';
import type { Me } from '../../api/client';
import { formatList } from '../../i18n/format';
import { useLocale } from '../../i18n/useLocale';
import { Badge, Button, Card, FormField, PasswordInput, TextInput } from '../../ui/base';
import { Skeleton } from '../../ui/data';
import { Caution, ErrorMessage, Notice, type Messages } from '../../ui/messages';
import { Confirm, useToast } from '../../ui/overlay';
import { useStartOidc } from '../auth/api';
import { useCallbackText, useOutcome } from '../auth/outcome';
import { CopyField } from '../integrations/CopyField';
import { AccessPicker } from '../members/AccessPicker';
import { useSettingsErrors } from './labels';
import { Section } from './parts';
import {
  changed,
  DISPLAY_NAME_MAX,
  domainsFrom,
  formOf,
  providerInput,
  secretState,
  useSetProvider,
  useSetSignInMode,
  useSignInSettings,
  type Provider,
  type ProviderForm,
  type SignInSettings,
} from './signInForm';
import styles from './Settings.module.css';

function useSignInErrors(): Messages {
  const { t } = useTranslation('shell');
  return {
    ...useSettingsErrors(),
    oidc_issuer_mismatch: t('settings.signIn.errors.issuerMismatch'),
    oidc_issuer_unreachable: t('settings.signIn.errors.issuerUnreachable'),
    sign_in_mode_oidc: t('settings.signIn.errors.modeOidc'),
    owner_not_linked: t('settings.signIn.errors.ownerNotLinked'),
    oidc_not_configured: t('settings.signIn.errors.notConfigured'),
    oidc_unavailable: t('auth:callback.unavailable'),
    too_many_attempts: t('auth:login.tooManyAttempts'),
  };
}

export function SignIn({ me }: { me: Me }) {
  const { t } = useTranslation('shell');
  const settings = useSignInSettings();
  return (
    <Section
      id="settings-sign-in"
      title={t('settings.signIn.title')}
      description={t('settings.signIn.description')}
    >
      {/* Once the provider's name is known, so the message does not change under the reader. */}
      {settings.isPending ? null : <LinkOutcome name={settings.data?.provider?.displayName} />}
      {settings.isError ? <ErrorMessage error={settings.error} /> : null}
      {settings.isPending ? (
        <Skeleton shape="block" />
      ) : settings.data === undefined ? null : (
        <>
          <ModeCard me={me} settings={settings.data} />
          <ProviderCard settings={settings.data} />
        </>
      )}
    </Section>
  );
}

/**
 * What the provider's callback said after "Save and check" or the user menu's link (R-4.5.28):
 * `?linked=1` or `?error=<code>`. Members see it too, in place of the settings (Settings.tsx).
 */
export function LinkOutcome({ name }: { name?: string | undefined }) {
  const { t } = useTranslation('shell');
  const outcome = useOutcome();
  const text = useCallbackText();
  if (outcome.error !== null) {
    return (
      <p role="alert" className="error">
        {text(outcome.error)}
      </p>
    );
  }
  if (!outcome.linked) return null;
  return (
    <Notice>
      {name === undefined ? t('settings.signIn.linkedNoName') : t('settings.signIn.linked', { name })}
    </Notice>
  );
}

/** How the workspace signs in, and for owners the switch, said in full before OK (R-4.5.31). */
function ModeCard({ me, settings }: { me: Me; settings: SignInSettings }) {
  const { t } = useTranslation('shell');
  const { provider, mode } = settings;
  const name = provider?.displayName ?? '';
  return (
    <Card className={styles['form']}>
      <h3 className={styles['subheading']}>{t('settings.signIn.mode.title')}</h3>
      <p className={styles['row']}>
        <Badge tone={mode === 'oidc' ? 'accent' : 'neutral'}>
          {mode === 'oidc' ? name : t('settings.signIn.mode.passwordBadge')}
        </Badge>
        <span>
          {mode === 'oidc' ? t('settings.signIn.mode.oidc', { name }) : t('settings.signIn.mode.password')}
        </span>
      </p>
      {me.role !== 'owner' ? (
        <p className={styles['description']}>{t('settings.signIn.mode.ownersOnly')}</p>
      ) : mode === 'oidc' ? (
        <SwitchMode to="password" me={me} provider={provider} />
      ) : provider === undefined ? (
        <p className={styles['description']}>{t('settings.signIn.mode.needsProvider')}</p>
      ) : (
        <SwitchMode to="oidc" me={me} provider={provider} />
      )}
    </Card>
  );
}

function SwitchMode({
  to,
  me,
  provider,
}: {
  to: 'password' | 'oidc';
  me: Me;
  provider: Provider | undefined;
}) {
  const { t } = useTranslation('shell');
  const { locale } = useLocale();
  const errors = useSignInErrors();
  const toast = useToast();
  const setMode = useSetSignInMode();
  const name = provider?.displayName ?? '';
  const domains = provider?.allowedDomains ?? [];
  const label =
    to === 'oidc' ? t('settings.signIn.mode.toOidc', { name }) : t('settings.signIn.mode.toPassword');
  const outcome =
    to === 'password'
      ? t('settings.signIn.mode.toPasswordText', { name })
      : domains.length === 0
        ? t('settings.signIn.mode.toOidcAnyDomain', { name })
        : t('settings.signIn.mode.toOidcText', {
            name,
            // An address is in one of the domains (R-4.5.27): "example.com or example.org".
            domains: formatList(locale, domains, 'disjunction'),
          });
  return (
    <div className={styles['row']}>
      <Confirm
        trigger={<Button>{label}</Button>}
        tone="primary"
        onOpenChange={() => {
          setMode.reset();
        }}
        title={
          to === 'oidc'
            ? t('settings.signIn.mode.toOidcTitle', { name })
            : t('settings.signIn.mode.toPasswordTitle')
        }
        description={outcome}
        confirmLabel={label}
        onConfirm={() =>
          setMode.mutateAsync({ body: { mode: to }, version: me.workspace.version }).then((answer) => {
            toast.success(
              answer.mode === 'oidc'
                ? t('settings.signIn.mode.switchedToOidc', { name, count: answer.endedSessions })
                : t('settings.signIn.mode.switchedToPassword'),
            );
          })
        }
      >
        {setMode.isError ? <ErrorMessage error={setMode.error} messages={errors} /> : null}
      </Confirm>
    </div>
  );
}

/**
 * The provider form: nothing is saved until Save (or "Save and check", which saves what changed, then
 * signs the reader in at the provider once to link them, R-4.5.27, and comes back here).
 */
function ProviderCard({ settings }: { settings: SignInSettings }) {
  const { t } = useTranslation('shell');
  const errors = useSignInErrors();
  const toast = useToast();
  const lines = useAllBusinessLines();
  const save = useSetProvider();
  const check = useStartOidc();
  const { provider, mode } = settings;
  // The provider the form was built from: Save sends its version, so a change someone else made
  // meanwhile (read in by a background refetch) is a conflict, not overwritten (R-5.1.28).
  const [base, setBase] = useState<Provider | undefined>(provider);
  const [form, setForm] = useState<ProviderForm>(() => formOf(provider));
  const set = (patch: Partial<ProviderForm>) => {
    setForm((f) => ({ ...f, ...patch }));
  };
  // In oidc mode the issuer and the client id stay as they are (R-4.5.19).
  const locked = mode === 'oidc';
  const secret = secretState(provider);
  // Which button was pressed: "Save and check" saves first, and is the one busy meanwhile.
  const [checking, setChecking] = useState(false);
  const busy = save.isPending || check.isPending;
  const send = async (): Promise<boolean> => {
    if (!changed(form, base)) return false;
    const saved = await save.mutateAsync({ body: providerInput(form), version: base?.version });
    // The form now shows what is stored (the domains normalised, R-4.5.19), so Save again sends
    // nothing; the secret is never read back, so its field empties.
    setBase(saved);
    setForm(formOf(saved));
    return true;
  };
  return (
    <Card>
      <form
        className={styles['form']}
        onSubmit={(e) => {
          e.preventDefault();
          setChecking(false);
          check.reset();
          send().then(
            (sent) => {
              if (sent) toast.success(t('settings.signIn.provider.saved'));
            },
            () => undefined, // said inline (save.error)
          );
        }}
      >
        <div>
          <h3 className={styles['subheading']}>{t('settings.signIn.provider.title')}</h3>
          <p className={styles['description']}>{t('settings.signIn.provider.description')}</p>
        </div>
        <CopyField
          label={t('settings.signIn.provider.redirectUri')}
          copyLabel={t('settings.signIn.provider.copyRedirectUri')}
          value={settings.redirectUri}
        />
        <FormField
          label={t('settings.signIn.provider.displayName')}
          hint={t('settings.signIn.provider.displayNameHint')}
        >
          <TextInput
            name="displayName"
            required
            maxLength={DISPLAY_NAME_MAX}
            value={form.displayName}
            onChange={(e) => {
              set({ displayName: e.target.value });
            }}
          />
        </FormField>
        <FormField
          label={t('settings.signIn.provider.issuer')}
          hint={locked ? t('settings.signIn.provider.locked') : t('settings.signIn.provider.issuerHint')}
        >
          <TextInput
            type="url"
            name="issuer"
            required
            spellCheck={false}
            disabled={locked}
            value={form.issuer}
            onChange={(e) => {
              set({ issuer: e.target.value });
            }}
          />
        </FormField>
        <FormField
          label={t('settings.signIn.provider.clientId')}
          {...(locked && { hint: t('settings.signIn.provider.locked') })}
        >
          <TextInput
            name="clientId"
            required
            spellCheck={false}
            autoComplete="off"
            disabled={locked}
            value={form.clientId}
            onChange={(e) => {
              set({ clientId: e.target.value });
            }}
          />
        </FormField>
        <FormField
          label={t('settings.signIn.provider.clientSecret')}
          hint={
            secret === 'none' ? (
              t('settings.signIn.provider.secretNone')
            ) : (
              <>
                <Badge tone={secret === 'stored' ? 'success' : 'warning'}>
                  {t(`settings.signIn.provider.secretBadge.${secret}`)}
                </Badge>{' '}
                {t(`settings.signIn.provider.secretHint.${secret}`)}
              </>
            )
          }
        >
          <PasswordInput
            name="clientSecret"
            // Not "off", which password managers ignore on a password field: they would offer the
            // reader's own CRM password here, and saving would send it as the provider's secret.
            autoComplete="new-password"
            value={form.clientSecret}
            onChange={(e) => {
              set({ clientSecret: e.target.value });
            }}
          />
        </FormField>
        <FormField
          label={t('settings.signIn.provider.domains')}
          hint={t('settings.signIn.provider.domainsHint')}
        >
          <TextInput
            name="allowedDomains"
            spellCheck={false}
            autoComplete="off"
            value={form.domains}
            onChange={(e) => {
              set({ domains: e.target.value });
            }}
          />
        </FormField>
        {domainsFrom(form.domains).length === 0 ? (
          <Caution>{t('settings.signIn.provider.domainsEmpty')}</Caution>
        ) : null}
        <AccessPicker
          label={t('settings.signIn.provider.newcomers')}
          hint={t('settings.signIn.provider.newcomersHint')}
          value={form.newcomers}
          onChange={(newcomers) => {
            set({ newcomers });
          }}
          lines={lines.data ?? []}
        />
        {save.isError ? <ErrorMessage error={save.error} messages={errors} /> : null}
        {check.isError ? <ErrorMessage error={check.error} messages={errors} /> : null}
        <p className={styles['description']}>{t('settings.signIn.provider.checkHint')}</p>
        <div className={styles['row']}>
          <Button type="submit" variant="primary" loading={save.isPending && !checking} disabled={busy}>
            {t('common:save')}
          </Button>
          <Button
            loading={checking && busy}
            disabled={busy}
            onClick={() => {
              setChecking(true);
              check.reset();
              send().then(
                () => {
                  check.mutate({ purpose: 'link' });
                },
                () => undefined, // said inline (save.error)
              );
            }}
          >
            {t('settings.signIn.provider.check')}
          </Button>
        </div>
      </form>
    </Card>
  );
}
