// The override of a refused outreach (docs/proposals/agents.md §3.8, docs/SPEC.md §3.14, R-5.1.25): when
// the outreach rules refuse a touch, a list addition or a draft marked sent, the dialog that sent it says
// which rule refused and why and, where a person may override it, asks for their written reason and
// sends the same command again with it ("Log anyway"). Do-not-contact can't be overridden: the dialog
// says to change the relationship's status instead. Agents never get here: the server refuses them
// whatever they send.
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { FormField, Textarea } from '../../ui/base';
import { deniedBy, OVERRIDE_MAX, overrideProblem, useOutreachRules, type OutreachDenied } from './api';
import { useOutreachLabels } from './labels';
import styles from './Outreach.module.css';

/**
 * The override state of a dialog whose command the outreach rules may refuse, over the command's
 * mutation: a refusal by the rules is kept (a later error of another kind leaves it shown), so the
 * reason typed and the rule stay while the person retries; `reset` forgets it and the mutation's error
 * when what is sent changes.
 */
export function useOverride(mutation: { error: unknown; reset: () => void }) {
  const { error } = mutation;
  const [denial, setDenial] = useState<OutreachDenied | null>(null);
  const [reason, setReason] = useState('');
  const [tried, setTried] = useState(false);
  const current = deniedBy(error);
  if (current !== null && current !== denial) setDenial(current);
  const problem = overrideProblem(reason);
  return {
    denial,
    /** The command's error to say as text: none for the refusal the fields say. */
    error: deniedBy(error) === null ? error : null,
    /** Whether the command may be sent (again): no refusal yet, or an overridable one with a reason. */
    ready: () => {
      if (denial === null) return true;
      setTried(true);
      return denial.overridable && problem === undefined;
    },
    /** The override to send with the command, once a refusal may be overridden. */
    body: denial?.overridable === true ? { outreachOverride: { reason } } : {},
    reset: () => {
      mutation.reset();
      setDenial(null);
      setTried(false);
    },
    fields:
      denial === null ? null : (
        <OverrideFields
          denial={denial}
          reason={reason}
          onReason={setReason}
          problem={tried ? problem : undefined}
        />
      ),
  };
}

/** The rule that refused, why, and the reason to override it (or why no one can). */
export function OverrideFields({
  denial,
  reason,
  onReason,
  problem,
}: {
  denial: OutreachDenied;
  reason: string;
  onReason: (reason: string) => void;
  /** Why the reason would be refused, once the person tried to send it. */
  problem: ReturnType<typeof overrideProblem>;
}) {
  const { t } = useTranslation('outreach');
  const labels = useOutreachLabels();
  // The rule's explanation as the rules in force give it (a workspace rule's, as an admin wrote it), never
  // the refusal's reason: that is the server's English, for logs.
  const rules = useOutreachRules();
  const given = rules.data?.rules.find((r) => r.key === denial.rule)?.explanation;
  return (
    <div className={styles['override']}>
      <div role="alert" className={styles['refusal']}>
        <p className={styles['refusalTitle']}>{t('override.title', { rule: denial.rule })}</p>
        <p className={styles['refusalText']}>{labels.explanation(denial.rule, given)}</p>
        {denial.country === undefined ? null : (
          <p className={styles['refusalText']}>
            {t('override.country', { country: labels.country(denial.country) })}
          </p>
        )}
        {denial.overridable ? null : <p className={styles['refusalText']}>{t('override.never')}</p>}
      </div>
      {denial.overridable ? (
        <FormField
          label={t('override.reason')}
          hint={t('override.hint')}
          error={
            problem === 'required'
              ? t('errors.reasonRequired')
              : problem === 'tooLong'
                ? t('errors.reasonTooLong', { max: OVERRIDE_MAX })
                : undefined
          }
        >
          <Textarea
            value={reason}
            rows={3}
            aria-required="true"
            onChange={(e) => {
              onReason(e.target.value);
            }}
          />
        </FormField>
      ) : null}
    </div>
  );
}
