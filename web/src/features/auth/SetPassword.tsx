import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useSetPassword } from '../../api/queries';
import { Link, useLinkToken, useRouter } from '../../app/router';
import { Field } from '../../ui/Field';
import { ErrorMessage, useInvalidInputText } from '../../ui/messages';
import { AuthLayout } from './AuthLayout';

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
  if (token === '') {
    return (
      <AuthLayout title={title}>
        <p role="alert" className="error">
          {t('missingToken')}
        </p>
        <p>
          <Link to="/forgot-password">{t('setPassword.requestNew')}</Link>
        </p>
      </AuthLayout>
    );
  }
  return (
    <AuthLayout title={title}>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          setPassword.mutate(
            { token, password },
            {
              onSuccess: () => {
                navigate('/', { replace: true });
              },
            },
          );
        }}
      >
        <Field
          label={t('setPassword.password')}
          type="password"
          name="new-password"
          autoComplete="new-password"
          required
          hint={t('passwordHint')}
          value={password}
          onChange={(e) => {
            setValue(e.target.value);
          }}
        />
        {setPassword.isError ? (
          <ErrorMessage
            error={setPassword.error}
            messages={{
              password_link_invalid: t('setPassword.linkInvalid'),
              invalid_input: invalidInput(setPassword.error),
              too_many_attempts: t('busy'),
            }}
          />
        ) : null}
        <button type="submit" className="primary" disabled={setPassword.isPending}>
          {t('setPassword.submit')}
        </button>
      </form>
      <p>
        <Link to="/forgot-password">{t('setPassword.requestNew')}</Link>
      </p>
    </AuthLayout>
  );
}
