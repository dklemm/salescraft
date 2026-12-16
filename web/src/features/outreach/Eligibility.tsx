// Outreach eligibility where people act (docs/proposals/agents.md §3.8, docs/SPEC.md §3.14 "Visible
// before acting", R-5.1.25): on a person's or an organisation's page, per business line the reader works
// in, a chip per channel ("Email allowed", "Email denied by DACH-cold-email") with the country the rules
// decided on and each denying rule's explanation in words; on a list's member, the chip of the list's
// channel. The explanation is shown as text beside the chip, never only in a tooltip.
import { useTranslation } from 'react-i18next';

import { useAllBusinessLines } from '../../api/queries';
import { Badge, Card } from '../../ui/base';
import { LineName } from '../records/dialogs';
import type { ChannelEligibility, Denial, Eligibility } from './api';
import { useOutreachLabels } from './labels';
import styles from './Outreach.module.css';

/** One channel's chip: allowed, or denied by its first denying rule. */
export function ChannelChip({ eligibility }: { eligibility: ChannelEligibility }) {
  const { t } = useTranslation('outreach');
  const labels = useOutreachLabels();
  const channel = labels.channel(eligibility.channel);
  const first = eligibility.denials[0];
  return eligibility.outcome === 'allowed' || first === undefined ? (
    <Badge tone="success">{t('eligibility.allowed', { channel })}</Badge>
  ) : (
    <Badge tone="danger">{t('eligibility.denied', { channel, rule: first.rule })}</Badge>
  );
}

/** Each denying rule once, with its explanation in words. */
function Explanations({ denials }: { denials: readonly Denial[] }) {
  const labels = useOutreachLabels();
  const seen = new Map<string, Denial>();
  for (const d of denials) if (!seen.has(d.rule)) seen.set(d.rule, d);
  if (seen.size === 0) return null;
  return (
    <ul className={styles['explanations']}>
      {[...seen.values()].map((d) => (
        <li key={d.rule}>
          <span className={styles['ruleKey']}>{d.rule}</span>{' '}
          <span>{labels.explanation(d.rule, d.explanation)}</span>
        </li>
      ))}
    </ul>
  );
}

/** A list member's eligibility on the list's channel: the chip and, when denied, why. */
export function MemberOutreach({ eligibility }: { eligibility: ChannelEligibility | undefined }) {
  if (eligibility === undefined) return null;
  return (
    <span className={styles['member']}>
      <span>
        <ChannelChip eligibility={eligibility} />
      </span>
      <Explanations denials={eligibility.denials} />
    </span>
  );
}

/** Where the rules took the country from, said in words. */
function Countries({ e }: { e: Eligibility }) {
  const { t } = useTranslation('outreach');
  const labels = useOutreachLabels();
  if (e.countrySource === 'unknown' || e.countries.length === 0) return <>{t('eligibility.unknown')}</>;
  return (
    <>
      {e.countrySource === 'record'
        ? t('eligibility.fromRecord', { countries: labels.countries(e.countries) })
        : t('eligibility.fromEmail', { countries: labels.countries(e.countries) })}
    </>
  );
}

/**
 * The outreach panel of a person's or an organisation's page: per business line the reader works in,
 * the chips of every channel, the country the rules decided on and why any channel is denied. Absent
 * (a deleted record) shows nothing.
 */
export function OutreachPanel({ outreach }: { outreach: readonly Eligibility[] | undefined }) {
  const { t } = useTranslation('outreach');
  const lines = useAllBusinessLines();
  if (outreach === undefined) return null;
  return (
    <Card className={styles['panel']}>
      <section aria-labelledby="outreach-eligibility">
        <h2 id="outreach-eligibility" className={styles['panelTitle']}>
          {t('eligibility.title')}
        </h2>
        <p className={styles['muted']}>{t('eligibility.description')}</p>
        {outreach.length === 0 ? (
          <p className={styles['muted']}>{t('eligibility.noLines')}</p>
        ) : (
          <ul className={styles['lines']}>
            {outreach.map((e) => (
              <li key={e.businessLineId} className={styles['line']}>
                <span className={styles['lineName']}>
                  {lines.data === undefined ? null : (
                    <LineName line={lines.data.find((l) => l.id === e.businessLineId)} />
                  )}
                </span>
                <ul className={styles['chips']} aria-label={t('eligibility.title')}>
                  {e.channels.map((c) => (
                    <li key={c.channel}>
                      <ChannelChip eligibility={c} />
                    </li>
                  ))}
                </ul>
                <p className={styles['muted']}>
                  <Countries e={e} />
                </p>
                <Explanations denials={e.channels.flatMap((c) => c.denials)} />
              </li>
            ))}
          </ul>
        )}
      </section>
    </Card>
  );
}
