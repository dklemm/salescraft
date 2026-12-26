import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useAcceptInvite } from '../../api/queries';
import { Link, Navigate, useLinkToken, useRouter } from '../../app/router';
import { Button, FormField, PasswordInput, TextInput } from '../../ui/base';
import { useInvalidInputText } from '../../ui/messages';
import { useSignInMethods, useStartOidc } from './api';
import { AuthAlert, AuthError, AuthForm, AuthIntro, AuthLayout } from './AuthLayout';

/**
 * Accept an invitation the way the workspace signs in (R-5.1.1, R-4.5.27): in `oidc` mode with the
 * provider ("Accept with <name>", the link's token sent along), or, without a token, by signing in; in
 * `password` mode with a password. When the methods cannot be read, the password form shows: the server
 * refuses it in `oidc` mode.
 */
export function AcceptInvite() {
  const { t } = useTranslation('common');
  const token = useLinkToken();
  const methods = useSignInMethods();
  if (methods.isPending) return <p className="loading">{t('loading')}</p>;
  const provider = methods.data?.mode === 'oidc' ? methods.data.oidc?.displayName : undefined;
  if (methods.data?.mode === 'oidc' && (token === '' || provider === undefined)) {
    return <Navigate to="/login" />;
  }
  if (provider !== undefined) return <AcceptWithProvider token={token} name={provider} />;
  return <AcceptWithPassword token={token} />;
}

/** Accept with the provider: the token, not the provider's email, says who was invited (R-4.5.27). */
function AcceptWithProvider({ token, name }: { token: string; name: string }) {
  const { t } = useTranslation('auth');
  const start = useStartOidc();
  return (
    <AuthLayout title={t('invite.title')}>
      <AuthIntro>{t('invite.providerIntro', { name })}</AuthIntro>
      {start.isError ? (
        <AuthError
          error={start.error}
          messages={{
            invite_not_found: t('invite.notFound'),
            invite_accepted: t('invite.accepted'),
            invite_revoked: t('invite.revoked'),
            invite_expired: t('invite.expired'),
            oidc_unavailable: t('callback.unavailable'),
            too_many_attempts: t('login.tooManyAttempts'),
          }}
        />
      ) : null}
      <Button
        variant="primary"
        fullWidth
        loading={start.isPending}
        onClick={() => {
          start.mutate({ purpose: 'accept_invite', inviteToken: token });
        }}
      >
        {t('invite.withProvider', { name })}
      </Button>
    </AuthLayout>
  );
}

/**
 * Accept with the link's token and a password (R-4.5.10 to R-4.5.13): a new person gives their name
 * and chooses a password; someone with an account enters its password. Signs in on success.
 */
function AcceptWithPassword({ token }: { token: string }) {
  const { t } = useTranslation('auth');
  const { navigate } = useRouter();
  const accept = useAcceptInvite();
  const invalidInput = useInvalidInputText(t('passwordInvalid'));
  const [name, setName] = useState('');
  const [password, setPassword] = useState('');
  if (token === '') {
    return (
      <AuthLayout title={t('invite.title')}>
        <AuthAlert>{t('missingToken')}</AuthAlert>
      </AuthLayout>
    );
  }
  return (
    <AuthLayout title={t('invite.title')} links={<Link to="/login">{t('forgot.back')}</Link>}>
      <AuthForm
        submit={t('invite.submit')}
        pending={accept.isPending}
        onSubmit={() => {
          accept.mutate(
            { token, password, ...(name.trim() === '' ? {} : { name: name.trim() }) },
            {
              onSuccess: () => {
                navigate('/', { replace: true });
              },
            },
          );
        }}
        error={
          accept.isError ? (
            <AuthError
              error={accept.error}
              messages={{
                invite_not_found: t('invite.notFound'),
                invite_accepted: t('invite.accepted'),
                invite_revoked: t('invite.revoked'),
                invite_expired: t('invite.expired'),
                already_member: t('invite.alreadyMember'),
                version_conflict: t('invite.versionConflict'),
                invalid_credentials: t('invite.wrongPassword'),
                invalid_input: invalidInput(accept.error),
                too_many_attempts: t('login.tooManyAttempts'),
                password_signin_disabled: t('setPassword.passwordsOff'),
              }}
            />
          ) : null
        }
      >
        <AuthIntro>{t('invite.intro')}</AuthIntro>
        <FormField label={t('invite.name')}>
          <TextInput
            name="name"
            autoComplete="name"
            maxLength={200}
            value={name}
            onChange={(e) => {
              setName(e.target.value);
            }}
          />
        </FormField>
        <FormField label={t('invite.password')} hint={t('invite.passwordHint')}>
          <PasswordInput
            name="password"
            autoComplete="new-password"
            required
            value={password}
            onChange={(e) => {
              setPassword(e.target.value);
            }}
          />
        </FormField>
      </AuthForm>
    </AuthLayout>
  );
}
