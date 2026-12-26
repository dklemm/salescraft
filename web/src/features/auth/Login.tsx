import { useQueryClient } from '@tanstack/react-query';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ApiError } from '../../api/client';
import { useLogin } from '../../api/queries';
import { Link, useRouter } from '../../app/router';
import { Button, FormField, PasswordInput, TextInput } from '../../ui/base';
import { authKeys, useSignInMethods, useStartOidc } from './api';
import { AuthAlert, AuthError, AuthForm, AuthIntro, AuthLayout } from './AuthLayout';
import { useCallbackText, useOutcome } from './outcome';

/**
 * Sign in the way the workspace does (R-4.5.18, R-5.1.1): with its provider only ("Sign in with
 * <name>") in `oidc` mode, with email and password in `password` mode. A refusal the provider's
 * callback sent back (`?error=`) is said above either. When the methods cannot be read, the password
 * form shows: the server refuses it in `oidc` mode, and the page then reads the methods again.
 */
export function Login() {
  const { t } = useTranslation('common');
  const methods = useSignInMethods();
  const outcome = useOutcome();
  // Set once an attempt on either form has its answer: an answer that turns the page to the other
  // form must not bring the callback's refusal back above it (R-5.1.1).
  const [answered, setAnswered] = useState(false);
  const error = answered ? null : outcome.error;
  const onAnswer = () => {
    setAnswered(true);
  };
  if (methods.isPending) return <p className="loading">{t('loading')}</p>;
  if (methods.data?.mode === 'oidc') {
    return <ProviderSignIn name={methods.data.oidc?.displayName} error={error} onAnswer={onAnswer} />;
  }
  return <PasswordSignIn error={error} onAnswer={onAnswer} />;
}

interface FormProps {
  /** The callback's refusal, or null. */
  error: string | null;
  /** Called when this form's attempt has its answer. */
  onAnswer: () => void;
}

/** The callback's refusal, until the person tries again. */
function CallbackError({ code }: { code: string }) {
  const text = useCallbackText();
  return <AuthAlert>{text(code)}</AuthAlert>;
}

function ProviderSignIn({ name, error, onAnswer }: FormProps & { name: string | undefined }) {
  const { t } = useTranslation('auth');
  const start = useStartOidc();
  if (name === undefined) {
    return (
      <AuthLayout title={t('login.title')}>
        <AuthAlert>{t('login.notConfigured')}</AuthAlert>
      </AuthLayout>
    );
  }
  return (
    <AuthLayout title={t('login.title')}>
      <AuthIntro>{t('login.providerIntro', { name })}</AuthIntro>
      {/* The start's refusal takes the callback's place: nothing moves while the browser leaves. */}
      {error !== null && !start.isError ? <CallbackError code={error} /> : null}
      {start.isError ? (
        <AuthError
          error={start.error}
          messages={{
            oidc_unavailable: t('callback.unavailable'),
            oidc_not_configured: t('login.notConfigured'),
            password_mode: t('callback.passwordMode'),
            too_many_attempts: t('login.tooManyAttempts'),
          }}
        />
      ) : null}
      <Button
        variant="primary"
        fullWidth
        loading={start.isPending}
        onClick={() => {
          start.mutate({ purpose: 'signin' }, { onError: onAnswer });
        }}
      >
        {t('login.withProvider', { name })}
      </Button>
    </AuthLayout>
  );
}

/** Sign in with email and password (R-4.5.6); a wrong password and rate limits are told apart. */
function PasswordSignIn({ error, onAnswer }: FormProps) {
  const { t } = useTranslation('auth');
  const { navigate } = useRouter();
  const client = useQueryClient();
  const login = useLogin();
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  return (
    <AuthLayout title={t('login.title')} links={<Link to="/forgot-password">{t('login.forgot')}</Link>}>
      {/* Until this attempt has its own answer. */}
      {error !== null && (login.isIdle || login.isPending) ? <CallbackError code={error} /> : null}
      <AuthForm
        submit={t('login.submit')}
        pending={login.isPending}
        onSubmit={() => {
          login.mutate(
            { email, password },
            {
              onSuccess: () => {
                onAnswer();
                navigate('/', { replace: true });
              },
              onError: (e) => {
                onAnswer();
                // Switched to the provider meanwhile: show its button.
                if (e instanceof ApiError && e.code === 'password_signin_disabled') {
                  void client.invalidateQueries({ queryKey: authKeys.methods });
                }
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
                password_signin_disabled: t('setPassword.passwordsOff'),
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
