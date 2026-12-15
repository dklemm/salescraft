// A deal's stage bar (docs/proposals/crm-core.md §3.5, docs/SPEC.md R-5.1.14): the stages of its pipeline
// in order, the current one marked and the ones before it shown as passed; pressing another stage moves an
// open deal there (deal.move with its version, at the top of that column, R-3.6.3). A closed or deleted
// deal's bar only shows where it is. Each stage shows its win probability beneath its name.
import { useTranslation } from 'react-i18next';

import { useCommand } from '../../api/catalogue';
import type { Schemas } from '../../api/client';
import { formatPercent } from '../../i18n/format';
import { useLocale } from '../../i18n/useLocale';
import { Button } from '../../ui/base';
import { cx } from '../../ui/base/cx';
import { ErrorMessage } from '../../ui/messages';
import { useToast } from '../../ui/overlay';
import { dealChanges, type Deal } from './api';
import styles from './Deals.module.css';
import { useDealErrors } from './labels';

export function StageBar({ deal, stages }: { deal: Deal; stages: readonly Schemas['Stage'][] }) {
  const { t } = useTranslation('deals');
  const { locale } = useLocale();
  const toast = useToast();
  const errors = useDealErrors();
  const move = useCommand('/v1/commands/deal.move', dealChanges);
  const current = stages.findIndex((s) => s.id === deal.stageId);
  const movable = deal.status === 'open' && deal.deletedAt === undefined;
  return (
    <nav aria-label={t('stages.label')} className={styles['stageNav']}>
      <ol className={styles['stages']}>
        {stages.map((stage, i) => {
          const here = i === current;
          return (
            <li key={stage.id} className={styles['stageItem']}>
              <Button
                size="sm"
                variant={here ? 'primary' : 'secondary'}
                className={cx(styles['stage'], i < current && styles['passed'])}
                aria-current={here ? 'step' : undefined}
                disabled={!movable || move.isPending}
                onClick={() => {
                  if (here) return;
                  move.mutate(
                    { body: { dealId: deal.id, stageId: stage.id }, version: deal.version },
                    {
                      onSuccess: () => {
                        toast.success(t('stages.moved', { stage: stage.name }));
                      },
                    },
                  );
                }}
              >
                {stage.name}
              </Button>
              <span
                className={styles['probability']}
                title={t('stages.probability', { probability: stage.winProbability })}
              >
                {formatPercent(locale, stage.winProbability)}
              </span>
            </li>
          );
        })}
      </ol>
      {move.error === null ? null : <ErrorMessage error={move.error} messages={errors} />}
    </nav>
  );
}
