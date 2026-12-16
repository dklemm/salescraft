// A PQL rule's form (docs/SPEC.md R-3.10.8, R-5.1.19): its name, score and whether it is active, and the
// condition builder over the three kinds, with the preview of how many current leads it would match.
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useCommand } from '../../api/catalogue';
import type { Schemas } from '../../api/client';
import { Button, Checkbox, FormField, Select, TextInput } from '../../ui/base';
import { useToast } from '../../ui/overlay';
import { FormDialog } from '../records/dialogs';
import { useDebounced } from '../records/useDebounced';
import styles from './Integrations.module.css';
import {
  KINDS,
  MAX_CONDITIONS,
  RULE_NAME_MAX,
  SIGNAL_TYPES,
  RANGES,
  conditionsJson,
  conditionsOf,
  draftOf,
  draftProblems,
  emptyDraft,
  ruleChanges,
  sameConditions,
  usePqlPreview,
  type ConditionDraft,
  type DraftField,
  type PqlRule,
} from './pql';
import { useRuleErrors, useSignalTypeLabel } from './labels';

type Product = Schemas['Product'];

/** The Select's value for a type of the product's own. */
const CUSTOM = 'custom';

/** How long the builder rests before the preview is asked for, in milliseconds. */
const PREVIEW_DEBOUNCE_MS = 300;

/** The score as typed: a whole number from 1 to 100, or undefined. */
export function parseRuleScore(text: string): number | undefined {
  const trimmed = text.trim();
  if (!/^\d{1,3}$/.test(trimmed)) return undefined;
  const n = Number(trimmed);
  return n >= 1 && n <= 100 ? n : undefined;
}

/** A new rule of the product (rule null), or a rule as it is, to change. */
export function RuleDialog({
  open,
  onOpenChange,
  product,
  rule,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  product: Product;
  rule: PqlRule | null;
}) {
  const { t } = useTranslation('integrations');
  const errors = useRuleErrors();
  const toast = useToast();
  const create = useCommand('/v1/commands/pql_rule.create', ruleChanges);
  const update = useCommand('/v1/commands/pql_rule.update', ruleChanges);
  const command = rule === null ? create : update;
  const [name, setName] = useState(rule?.name ?? '');
  const [score, setScore] = useState(rule === null ? '' : String(rule.score));
  const [active, setActive] = useState(rule?.active ?? true);
  const [drafts, setDrafts] = useState<ConditionDraft[]>(
    rule === null ? [emptyDraft()] : rule.conditions.map(draftOf),
  );
  // Problems show once the person has tried to save, so a new condition is not red as it is added.
  const [tried, setTried] = useState(false);
  const conditions = conditionsOf(drafts);
  // The JSON, not the array: conditionsOf makes a new array every render, which would restart the wait.
  const settled = useDebounced(conditionsJson(conditions), PREVIEW_DEBOUNCE_MS);
  // The dialog stays mounted while closed; the preview is asked for only while it is open.
  const preview = usePqlPreview(product.id, settled, open);
  const scoreValue = parseRuleScore(score);
  const done = (answer: { name: string; evaluation: Schemas['PQLEvaluation'] }) => {
    onOpenChange(false);
    toast.success(t('rules.saved', { name: answer.name, changed: answer.evaluation.changed }));
  };
  const change = (index: number, patch: Partial<ConditionDraft>) => {
    setDrafts((ds) => ds.map((d, i) => (i === index ? { ...d, ...patch } : d)));
  };
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      size="lg"
      title={
        rule === null
          ? t('rules.form.newTitle', { product: product.name })
          : t('rules.form.editTitle', { name: rule.name })
      }
      description={t('rules.form.description')}
      submitLabel={t('rules.form.save')}
      busy={command.isPending}
      error={command.error}
      errors={errors}
      onSubmit={() => {
        setTried(true);
        if (conditions === null || scoreValue === undefined) return;
        const trimmed = name.trim();
        if (rule === null) {
          create.mutate(
            { body: { productId: product.id, name: trimmed, score: scoreValue, active, conditions } },
            { onSuccess: done },
          );
          return;
        }
        update.mutate(
          {
            body: {
              ruleId: rule.id,
              ...(trimmed !== rule.name && { name: trimmed }),
              ...(scoreValue !== rule.score && { score: scoreValue }),
              ...(active !== rule.active && { active }),
              ...(!sameConditions(conditions, rule.conditions) && { conditions }),
            },
            version: rule.version,
          },
          { onSuccess: done },
        );
      }}
    >
      <FormField label={t('rules.form.name')} hint={t('rules.form.nameHint')}>
        <TextInput
          required
          maxLength={RULE_NAME_MAX}
          value={name}
          onChange={(e) => {
            setName(e.target.value);
          }}
        />
      </FormField>
      <FormField
        label={t('rules.form.score')}
        hint={t('rules.form.scoreHint')}
        error={tried && scoreValue === undefined ? t('rules.form.scoreInvalid') : undefined}
      >
        <TextInput
          inputMode="numeric"
          value={score}
          onChange={(e) => {
            setScore(e.target.value);
          }}
        />
      </FormField>
      <Checkbox
        label={t('rules.form.active')}
        checked={active}
        onCheckedChange={(next) => {
          setActive(next === true);
        }}
      />
      <div className={styles['conditions']}>
        <p className={styles['muted']}>{t('rules.form.conditionsText')}</p>
        {drafts.map((d, i) => (
          <ConditionFields
            // Conditions have no ids; their place is who they are while the dialog is open.
            key={i}
            index={i}
            draft={d}
            tried={tried}
            removable={drafts.length > 1}
            onChange={(patch) => {
              change(i, patch);
            }}
            onRemove={() => {
              setDrafts((ds) => ds.filter((_, j) => j !== i));
            }}
          />
        ))}
        <div>
          <Button
            size="sm"
            disabled={drafts.length >= MAX_CONDITIONS}
            onClick={() => {
              setDrafts((ds) => [...ds, emptyDraft()]);
            }}
          >
            {t('rules.form.addCondition')}
          </Button>
        </div>
        <p role="status" className={styles['muted']}>
          {conditions !== null && preview.data !== undefined
            ? t('rules.form.preview', { matching: preview.data.matching, leads: preview.data.leads })
            : ''}
        </p>
      </div>
    </FormDialog>
  );
}

/** One condition: its kind, its signal type, and the fields of its kind. */
function ConditionFields({
  index,
  draft,
  tried,
  removable,
  onChange,
  onRemove,
}: {
  index: number;
  draft: ConditionDraft;
  tried: boolean;
  removable: boolean;
  onChange: (patch: Partial<ConditionDraft>) => void;
  onRemove: () => void;
}) {
  const { t } = useTranslation('integrations');
  const typeLabel = useSignalTypeLabel();
  const headingId = useId();
  const problems = draftProblems(draft);
  const error = (field: DraftField) => {
    const problem = problems[field];
    if (!tried || problem === undefined) return undefined;
    return problem === 'range' && (field === 'count' || field === 'withinDays')
      ? t('rules.form.problem.range', RANGES[field])
      : t(`rules.form.problem.${problem}`);
  };
  const text = (field: 'property' | 'value' | 'count' | 'withinDays', numeric = false) => (
    <FormField label={t(`rules.form.${field}`)} error={error(field)}>
      <TextInput
        {...(numeric && { inputMode: 'numeric' as const })}
        autoComplete="off"
        value={draft[field]}
        onChange={(e) => {
          onChange({ [field]: e.target.value });
        }}
      />
    </FormField>
  );
  const label = t('rules.form.condition', { n: index + 1 });
  return (
    <div role="group" aria-labelledby={headingId} className={styles['condition']}>
      <div className={styles['conditionHead']}>
        <h3 id={headingId} className={styles['conditionTitle']}>
          {label}
        </h3>
        {removable ? (
          <Button
            size="sm"
            variant="ghost"
            aria-label={t('rules.form.remove', { n: index + 1 })}
            onClick={onRemove}
          >
            {t('rules.form.removeShort')}
          </Button>
        ) : null}
      </div>
      <div className={styles['conditionFields']}>
        <FormField label={t('rules.form.kind')}>
          <Select
            value={draft.kind}
            options={KINDS.map((k) => ({ value: k, label: t(`rules.kind.${k}`) }))}
            onValueChange={(kind) => {
              onChange({ kind: kind as ConditionDraft['kind'] });
            }}
          />
        </FormField>
        <FormField label={t('rules.form.type')}>
          <Select
            value={draft.custom ? CUSTOM : draft.type}
            options={[
              ...SIGNAL_TYPES.map((s) => ({ value: s, label: typeLabel(s) })),
              { value: CUSTOM, label: t('rules.form.customType') },
            ]}
            onValueChange={(value) => {
              onChange(value === CUSTOM ? { custom: true, type: '' } : { custom: false, type: value });
            }}
          />
        </FormField>
        {draft.custom ? (
          <FormField
            label={t('rules.form.typeName')}
            hint={t('rules.form.typeNameHint')}
            error={error('type')}
          >
            <TextInput
              autoComplete="off"
              spellCheck={false}
              value={draft.type}
              onChange={(e) => {
                onChange({ type: e.target.value });
              }}
            />
          </FormField>
        ) : null}
        {draft.kind === 'property_at_least' ? (
          <>
            {text('property')}
            {text('value')}
          </>
        ) : null}
        {draft.kind === 'count_at_least' ? (
          <>
            {text('count', true)}
            {text('withinDays', true)}
          </>
        ) : null}
      </div>
    </div>
  );
}
