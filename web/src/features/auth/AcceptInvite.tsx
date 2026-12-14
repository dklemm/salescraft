import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useAcceptInvite } from '../../api/queries';
import { Link, useLinkToken, useRouter } from '../../app/router';
import { Field } from '../../ui/Field';
import { ErrorMessage, useInvalidInputText } from '../../ui/messages';
import { AuthLayout } from './AuthLayout';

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
        <p role="alert" className="error">
          {t('missingToken')}
        </p>
      </AuthLayout>
    );
  }
  return (
    <AuthLayout title={t('invite.title')}>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          accept.mutate(
            { token, password, ...(name.trim() === '' ? {} : { name: name.trim() }) },
            {
              onSuccess: () => {
                navigate('/', { replace: true });
              },
            },
          );
        }}
      >
        <p>{t('invite.intro')}</p>
        <Field
          label={t('invite.name')}
          name="name"
          autoComplete="name"
          maxLength={200}
          value={name}
          onChange={(e) => {
            setName(e.target.value);
          }}
        />
        <Field
          label={t('invite.password')}
          type="password"
          name="password"
          autoComplete="new-password"
          required
          hint={t('invite.passwordHint')}
          value={password}
          onChange={(e) => {
            setPassword(e.target.value);
          }}
        />
        {accept.isError ? (
          <ErrorMessage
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
        ) : null}
        <button type="submit" className="primary" disabled={accept.isPending}>
          {t('invite.submit')}
        </button>
      </form>
      <p>
        <Link to="/login">{t('forgot.back')}</Link>
      </p>
    </AuthLayout>
  );
}
