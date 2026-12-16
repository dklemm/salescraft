// The deals behind a figure (docs/SPEC.md R-3.16.12, R-5.1.27): a click on a bar, a column, a tile or a
// row opens them in a drawer, each linking to its deal's page; a stage's figure also opens the board.
import { useTranslation } from 'react-i18next';

import { Link } from '../../app/router';
import { formatDate } from '../../i18n/format';
import { Badge } from '../../ui/base';
import { Table, type Column } from '../../ui/data';
import { Drawer } from '../../ui/overlay';
import { dealPath, type Deal } from '../deals/api';
import { useReportDeals, type DealsQuery, type Scope } from './api';
import { useReportFormat } from './format';
import { ReportError } from './parts';
import styles from './Reports.module.css';

/** A figure to open: its name and the deals it counts, in one or more lists. */
export interface Drill {
  title: string;
  sections: readonly { label?: string; query: DealsQuery }[];
  /** A stage's figure: the board of this pipeline is one click away. */
  board?: string | undefined;
}

export function DealsDrawer({
  drill,
  scope,
  onClose,
}: {
  drill: Drill | null;
  scope: Scope;
  onClose: () => void;
}) {
  const { t } = useTranslation('reports');
  return (
    <Drawer
      open={drill !== null}
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={drill?.title ?? ''}
      description={t('drill.description')}
    >
      {drill === null ? null : (
        <div className={styles['drill']}>
          {drill.board === undefined ? null : (
            <Link to={`/deals?pipeline=${encodeURIComponent(drill.board)}`} className={styles['link']}>
              {t('drill.board')}
            </Link>
          )}
          {drill.sections.map((s) => (
            <DealsSection key={s.label ?? ''} label={s.label} scope={scope} query={s.query} />
          ))}
        </div>
      )}
    </Drawer>
  );
}

function DealsSection({
  label,
  scope,
  query,
}: {
  label?: string | undefined;
  scope: Scope;
  query: DealsQuery;
}) {
  const { t } = useTranslation('reports');
  const f = useReportFormat();
  const deals = useReportDeals(scope, query);
  const columns: Column<Deal>[] = [
    {
      key: 'title',
      header: t('drill.deal'),
      cell: (d) => (
        <Link to={dealPath(d.id)} className={styles['link']}>
          {d.title}
        </Link>
      ),
    },
    {
      key: 'value',
      header: t('drill.value'),
      numeric: true,
      cell: (d) => (d.valueIncomplete.length > 0 ? t('drill.unpriced') : f.money(d.currency, d.valueMinor)),
    },
    { key: 'when', header: t('drill.when'), cell: (d) => <When deal={d} /> },
  ];
  const caption = label ?? t('drill.deals');
  return (
    <section className={styles['drillSection']} aria-label={caption}>
      {label === undefined ? null : <h3 className={styles['subheading']}>{label}</h3>}
      {deals.isError ? <ReportError error={deals.error} /> : null}
      <Table
        caption={caption}
        columns={columns}
        rows={deals.data?.deals ?? []}
        rowKey={(d) => d.id}
        loading={deals.isPending}
        skeletonRows={3}
        empty={<p className={styles['muted']}>{t('drill.none')}</p>}
      />
      {deals.data?.truncated === true ? (
        <p className={styles['muted']}>{t('drill.truncated', { count: deals.data.deals.length })}</p>
      ) : null}
    </section>
  );
}

/** When the deal closed, or is expected to: the date the figure is about. */
function When({ deal }: { deal: Deal }) {
  const { t } = useTranslation('reports');
  const f = useReportFormat();
  if (deal.status === 'won' && deal.wonAt !== undefined) {
    return (
      <span className={styles['when']}>
        <Badge tone="success">{t('status.won')}</Badge> {formatDate(f.locale, deal.wonAt)}
      </span>
    );
  }
  if (deal.status === 'lost' && deal.lostAt !== undefined) {
    return (
      <span className={styles['when']}>
        <Badge tone="danger">{t('status.lost')}</Badge> {formatDate(f.locale, deal.lostAt)}
      </span>
    );
  }
  return (
    <span>
      {deal.expectedCloseDate === undefined ? t('drill.noCloseDate') : f.day(deal.expectedCloseDate)}
    </span>
  );
}
