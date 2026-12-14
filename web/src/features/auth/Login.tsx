import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useLogin } from '../../api/queries';
import { Link, useRouter } from '../../app/router';
import { Field } from '../../ui/Field';
import { ErrorMessage } from '../../ui/messages';
import { AuthLayout } from './AuthLayout';

/** Sign in with email and password (R-4.5.6); a wrong password and rate limits are told apart. */
export function Login() {
  const { t } = useTranslation('auth');
  const { navigate } = useRouter();
  const login = useLogin();
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  return (
    <AuthLayout title={t('login.title')}>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          login.mutate(
            { email, password },
            {
              onSuccess: () => {
                navigate('/', { replace: true });
              },
            },
          );
        }}
      >
        <Field
          label={t('login.email')}
          type="email"
          name="email"
          autoComplete="username"
          required
          value={email}
          onChange={(e) => {
            setEmail(e.target.value);
          }}
        />
        <Field
          label={t('login.password')}
          type="password"
          name="password"
          autoComplete="current-password"
          required
          value={password}
          onChange={(e) => {
            setPassword(e.target.value);
          }}
        />
        {login.isError ? (
          <ErrorMessage
            error={login.error}
            messages={{
              invalid_credentials: t('login.invalidCredentials'),
              too_many_attempts: t('login.tooManyAttempts'),
            }}
          />
        ) : null}
        <button type="submit" className="primary" disabled={login.isPending}>
          {login.isPending ? t('login.submitting') : t('login.submit')}
        </button>
      </form>
      <p>
        <Link to="/forgot-password">{t('login.forgot')}</Link>
      </p>
    </AuthLayout>
  );
}
