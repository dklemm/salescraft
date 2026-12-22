import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ApiError } from '../../api/client';
import { useSetPassword } from '../../api/queries';
import { Link, useLinkToken, useRouter } from '../../app/router';
import { FormField, PasswordInput } from '../../ui/base';
import { useInvalidInputText } from '../../ui/messages';
import { AuthAlert, AuthError, AuthForm, AuthLayout } from './AuthLayout';

/**
 * A new password with the link from an email: a reset link (/reset-password) or the first owner's
 * set-password link (/set-password), both R-4.5.16 and R-4.5.17. Signs in on success.
 */
export function SetPassword({ mode }: { mode: 'reset' | 'set' }) {
  const { t } = useTranslation('auth');
  const { navigate } = useRouter();
  const token = useLinkToken();
  const setPassword = useSetPassword();
  const invalidInput = useInvalidInputText(t('passwordInvalid'));
  const [password, setValue] = useState('');
  const title = mode === 'reset' ? t('setPassword.titleReset') : t('setPassword.titleSet');
  // In a workspace that signs in with its provider a new link would never arrive (R-4.5.32), so the
  // way on is the sign-in page.
  const passwordsOff =
    setPassword.error instanceof ApiError && setPassword.error.code === 'password_signin_disabled';
  const links = passwordsOff ? (
    <Link to="/login">{t('setPassword.signIn')}</Link>
  ) : (
    <Link to="/forgot-password">{t('setPassword.requestNew')}</Link>
  );
  if (token === '') {
    return (
      <AuthLayout title={title} links={links}>
        <AuthAlert>{t('missingToken')}</AuthAlert>
      </AuthLayout>
    );
  }
  return (
    <AuthLayout title={title} links={links}>
      <AuthForm
        submit={t('setPassword.submit')}
        pending={setPassword.isPending}
        onSubmit={() => {
          setPassword.mutate(
            { token, password },
            {
              onSuccess: () => {
                navigate('/', { replace: true });
              },
            },
          );
        }}
        error={
          setPassword.isError ? (
            <AuthError
              error={setPassword.error}
              messages={{
                password_link_invalid: t('setPassword.linkInvalid'),
                password_signin_disabled: t('setPassword.passwordsOff'),
                invalid_input: invalidInput(setPassword.error),
                too_many_attempts: t('busy'),
              }}
            />
          ) : null
        }
      >
        <FormField label={t('setPassword.password')} hint={t('passwordHint')}>
          <PasswordInput
            name="new-password"
            autoComplete="new-password"
            required
            value={password}
            onChange={(e) => {
              setValue(e.target.value);
            }}
          />
        </FormField>
      </AuthForm>
    </AuthLayout>
  );
}
