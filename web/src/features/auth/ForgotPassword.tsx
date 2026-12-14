import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useRequestReset } from '../../api/queries';
import { Link } from '../../app/router';
import { Field } from '../../ui/Field';
import { ErrorMessage, Notice } from '../../ui/messages';
import { AuthLayout } from './AuthLayout';

/**
 * Ask for a reset link (R-4.5.15). The server answers the same whether or not the email has an
 * account, and so does this page.
 */
export function ForgotPassword() {
  const { t } = useTranslation('auth');
  const request = useRequestReset();
  const [email, setEmail] = useState('');
  return (
    <AuthLayout title={t('forgot.title')}>
      {request.isSuccess ? (
        <Notice>{t('forgot.sent', { email: request.variables.email })}</Notice>
      ) : (
        <form
          onSubmit={(e) => {
            e.preventDefault();
            request.mutate({ email });
          }}
        >
          <p>{t('forgot.intro')}</p>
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
          {request.isError ? <ErrorMessage error={request.error} /> : null}
          <button type="submit" className="primary" disabled={request.isPending}>
            {t('forgot.submit')}
          </button>
        </form>
      )}
      <p>
        <Link to="/login">{t('forgot.back')}</Link>
      </p>
    </AuthLayout>
  );
}
