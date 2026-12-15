import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useRequestReset } from '../../api/queries';
import { Link } from '../../app/router';
import { FormField, TextInput } from '../../ui/base';
import { AuthError, AuthForm, AuthIntro, AuthLayout, AuthNotice } from './AuthLayout';

/**
 * Ask for a reset link (R-4.5.15). The server answers the same whether or not the email has an
 * account, and so does this page.
 */
export function ForgotPassword() {
  const { t } = useTranslation('auth');
  const request = useRequestReset();
  const [email, setEmail] = useState('');
  return (
    <AuthLayout title={t('forgot.title')} links={<Link to="/login">{t('forgot.back')}</Link>}>
      {request.isSuccess ? (
        <AuthNotice>{t('forgot.sent', { email: request.variables.email })}</AuthNotice>
      ) : (
        <AuthForm
          submit={t('forgot.submit')}
          pending={request.isPending}
          onSubmit={() => {
            request.mutate({ email });
          }}
          error={request.isError ? <AuthError error={request.error} /> : null}
        >
          <AuthIntro>{t('forgot.intro')}</AuthIntro>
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
        </AuthForm>
      )}
    </AuthLayout>
  );
}
