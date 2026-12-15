import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useAcceptInvite } from '../../api/queries';
import { Link, useLinkToken, useRouter } from '../../app/router';
import { FormField, PasswordInput, TextInput } from '../../ui/base';
import { useInvalidInputText } from '../../ui/messages';
import { AuthAlert, AuthError, AuthForm, AuthIntro, AuthLayout } from './AuthLayout';

/**
 * Accept an invitation with the link's token (R-4.5.10 to R-4.5.13): a new person gives their name
 * and chooses a password; someone with an account enters its password. Signs in on success.
 */
export function AcceptInvite() {
  const { t } = useTranslation('auth');
  const { navigate } = useRouter();
  const token = useLinkToken();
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
