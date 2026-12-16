import { useTranslation } from 'react-i18next';

import { useAllProducts } from '../../api/catalogue';
import { useBusinessLines } from '../../api/queries';
import { Link, useSearchParams } from '../../app/router';
import { FormField, Select } from '../../ui/base';
import { EmptyState } from '../../ui/data';
import { ErrorMessage } from '../../ui/messages';
import { Section } from '../settings/parts';
import { CaptureTokens } from './CaptureTokens';
import { IngestKeys } from './IngestKeys';
import styles from './Integrations.module.css';
import { PqlRules } from './PqlRules';

/** Where products are added (R-5.1.8). */
export const PRODUCTS_PATH = '/settings/products';

/**
 * Settings › Integrations (docs/SPEC.md R-5.1.19): how other apps reach the workspace. Capture tokens;
 * then the products' ingest keys and PQL rules, for the product chosen (`?product=`; at first, the first
 * product in use; docs/assumptions/inbound.md#a120). Archived products are offered too, marked and after
 * those in use, since their keys still sign (R-3.10.3) and must stay revocable (assumed 2026-12-16).
 */
export function Integrations() {
  return (
    <>
      <CaptureTokens />
      <ProductIntegrations />
    </>
  );
}

function ProductIntegrations() {
  const { t } = useTranslation('integrations');
  const products = useAllProducts();
  const lines = useBusinessLines();
  const [params, setParams] = useSearchParams();
  // In use first, then archived; each in the order the server lists them.
  const all = [
    ...(products.data ?? []).filter((p) => p.archivedAt === undefined),
    ...(products.data ?? []).filter((p) => p.archivedAt !== undefined),
  ];
  const chosen = all.find((p) => p.id === params.get('product')) ?? all[0];
  const lineName = (id: string) => lines.data?.find((l) => l.id === id)?.name;
  return (
    <>
      <Section id="integrations-products" title={t('products.title')} description={t('products.description')}>
        {products.isError ? <ErrorMessage error={products.error} /> : null}
        {products.isSuccess && all.length === 0 ? (
          <EmptyState
            headingLevel={3}
            title={t('products.emptyTitle')}
            description={t('products.emptyText')}
            action={
              <Link to={PRODUCTS_PATH} className={styles['link']}>
                {t('products.add')}
              </Link>
            }
          />
        ) : null}
        {chosen === undefined ? null : (
          <FormField label={t('products.product')} className={styles['picker']}>
            <Select
              value={chosen.id}
              options={all.map((p) => {
                const line = lineName(p.businessLineId);
                const label = line === undefined ? p.name : t('products.option', { product: p.name, line });
                return {
                  value: p.id,
                  label: p.archivedAt === undefined ? label : t('products.archivedOption', { label }),
                };
              })}
              onValueChange={(product) => {
                setParams({ product });
              }}
            />
          </FormField>
        )}
      </Section>
      {chosen === undefined ? null : (
        <>
          <IngestKeys key={`keys-${chosen.id}`} product={chosen} />
          <PqlRules key={`rules-${chosen.id}`} product={chosen} />
        </>
      )}
    </>
  );
}
