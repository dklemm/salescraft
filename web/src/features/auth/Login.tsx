import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useLogin } from '../../api/queries';
import { Link, useRouter } from '../../app/router';
import { FormField, PasswordInput, TextInput } from '../../ui/base';
import { AuthError, AuthForm, AuthLayout } from './AuthLayout';

/** Sign in with email and password (R-4.5.6); a wrong password and rate limits are told apart. */
export function Login() {
  const { t } = useTranslation('auth');
  const { navigate } = useRouter();
  const login = useLogin();
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  return (
    <AuthLayout title={t('login.title')} links={<Link to="/forgot-password">{t('login.forgot')}</Link>}>
      <AuthForm
        submit={t('login.submit')}
        pending={login.isPending}
        onSubmit={() => {
          login.mutate(
            { email, password },
            {
              onSuccess: () => {
                navigate('/', { replace: true });
              },
            },
          );
        }}
        error={
          login.isError ? (
            <AuthError
              error={login.error}
              messages={{
                invalid_credentials: t('login.invalidCredentials'),
                too_many_attempts: t('login.tooManyAttempts'),
              }}
            />
          ) : null
        }
      >
        <FormField label={t('login.email')}>
          <TextInput
            type="email"
            name="email"
            autoComplete="username"
            required
            value={email}
            onChange={(e) => {
              setEmail(e.target.value);
            }}
          />
        </FormField>
        <FormField label={t('login.password')}>
          <PasswordInput
            name="password"
            autoComplete="current-password"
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
