// An agent's policy grid (docs/proposals/agents.md §3.8, docs/SPEC.md R-3.13.1 to R-3.13.3, R-5.1.23):
// every data command and query, grouped by category in the order of R-3.13.1, each a segmented
// Auto · Propose · Deny control (a query offers no Propose) with its default marked, and "Reset to default"
// where the agent has its own. Each change is one agent.set_policy, sent with the agent's version
// (If-Match), which the change moves; a refusal is said above the grid and the agent read again.
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useCommand } from '../../api/catalogue';
import { Badge, Button, FormField, RadioGroup, TextInput } from '../../ui/base';
import { ErrorMessage } from '../../ui/messages';
import { useCommandWords } from '../approvals/labels';
import {
  agentChanges,
  choicesOf,
  policyGroups,
  type AgentDetail,
  type Policy,
  type PolicyEntry,
} from './api';
import styles from './Agents.module.css';
import { useAgentErrors } from './AgentsPage';

/** The entries whose name or words hold the text typed (case aside); all of them for none. */
export function matching(
  policy: readonly PolicyEntry[],
  typed: string,
  words: (command: string) => string,
): PolicyEntry[] {
  const q = typed.trim().toLowerCase();
  if (q === '') return [...policy];
  return policy.filter((e) => e.name.toLowerCase().includes(q) || words(e.name).toLowerCase().includes(q));
}

export function PolicyGrid({ agent }: { agent: AgentDetail }) {
  const { t } = useTranslation('agents');
  const words = useCommandWords();
  const errors = useAgentErrors();
  const set = useCommand('/v1/commands/agent.set_policy', agentChanges);
  const [typed, setTyped] = useState('');
  const [saving, setSaving] = useState<string | null>(null);
  const change = (entry: PolicyEntry, policy: Policy | 'default') => {
    setSaving(entry.name);
    set.mutate(
      { body: { agentId: agent.id, command: entry.name, policy }, version: agent.version },
      {
        onSettled: () => {
          setSaving(null);
        },
      },
    );
  };
  const groups = policyGroups(matching(agent.policy, typed, words));
  return (
    <div className={styles['tab']}>
      <p className={styles['muted']}>{t('policy.text')}</p>
      <FormField label={t('policy.find')} className={styles['find']}>
        <TextInput
          type="search"
          autoComplete="off"
          value={typed}
          onChange={(e) => {
            setTyped(e.target.value);
          }}
        />
      </FormField>
      {set.isError ? <ErrorMessage error={set.error} messages={errors} /> : null}
      {groups.length === 0 ? <p className={styles['muted']}>{t('policy.none')}</p> : null}
      {groups.map(({ category, entries }) => (
        <section key={category} aria-labelledby={`policy-${category}`} className={styles['group']}>
          <h3 id={`policy-${category}`} className={styles['subheading']}>
            {t(`categories.${category}`)}
          </h3>
          <ul className={styles['entries']}>
            {entries.map((entry) => (
              <li key={entry.name} className={styles['entry']}>
                <div className={styles['entryName']}>
                  <span>{words(entry.name)}</span>
                  {words(entry.name) === entry.name ? null : (
                    <code className={styles['code']}>{entry.name}</code>
                  )}
                  {entry.override === undefined ? null : <Badge tone="accent">{t('policy.own')}</Badge>}
                </div>
                <div className={styles['entryControl']}>
                  <RadioGroup
                    label={t('policy.label', { command: words(entry.name) })}
                    className={styles['segmented']}
                    orientation="horizontal"
                    value={entry.policy}
                    disabled={saving !== null}
                    options={choicesOf(entry).map((p) => ({
                      value: p,
                      label:
                        p === entry.default
                          ? t('policy.withDefault', { policy: t(`policies.${p}`) })
                          : t(`policies.${p}`),
                    }))}
                    onValueChange={(next) => {
                      if (next !== entry.policy) change(entry, next as Policy);
                    }}
                  />
                  {entry.override === undefined ? null : (
                    <Button
                      size="sm"
                      variant="ghost"
                      disabled={saving !== null}
                      loading={saving === entry.name}
                      onClick={() => {
                        change(entry, 'default');
                      }}
                      aria-label={t('policy.resetNamed', { command: words(entry.name) })}
                    >
                      {t('policy.reset')}
                    </Button>
                  )}
                </div>
              </li>
            ))}
          </ul>
        </section>
      ))}
    </div>
  );
}
