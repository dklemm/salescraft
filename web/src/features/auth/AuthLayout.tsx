import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

/** The frame of the pages before sign-in: the product's name and the page's form. */
export function AuthLayout({ title, children }: { title: string; children: ReactNode }) {
  const { t } = useTranslation('common');
  return (
    <main className="auth">
      <p className="brand">{t('appName')}</p>
      <h1>{title}</h1>
      {children}
    </main>
  );
}
