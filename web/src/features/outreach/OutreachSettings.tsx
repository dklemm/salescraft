// Settings › Outreach (`/settings/outreach`, docs/proposals/agents.md §3.8, docs/SPEC.md R-3.14.5,
// R-3.14.6, R-5.1.25), for owners and admins: a banner saying the rules are a safety net, not legal
// advice; the rules in force in plain words (the built-in ones as shipped, the workspace's own with
// "Remove rule"; docs/assumptions/agents.md#a6) and "Add rule"; the verified countries with what the
// admin checked, who and when, "Verify a country" (a country by its name in the reader's language and a
// required note) and "Remove verification".
import { useCallback, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useMembers } from '../../api/queries';
import { formatDate } from '../../i18n/format';
import { useLocale } from '../../i18n/useLocale';
import { Badge, Button, Checkbox, FormField, Icon, IconButton, Textarea, TextInput } from '../../ui/base';
import { EmptyState, Table, type Column } from '../../ui/data';
import { ErrorMessage } from '../../ui/messages';
import { Confirm, useToast } from '../../ui/overlay';
import { displayName } from '../../ui/people';
import { CountrySelect } from '../contacts/ContactFields';
import { FormDialog, RowMenu, useDialog } from '../records/dialogs';
import { Section } from '../settings/parts';
import {
  BASES,
  CHANNELS,
  EXPLANATION_MAX,
  noteProblem,
  NOTE_MAX,
  useOutreachRules,
  useRuleCommand,
  useVerifiedCountries,
  validKey,
  type Basis,
  type Channel,
  type Rule,
  type VerifiedCountry,
} from './api';
import { useOutreachErrors, useOutreachLabels } from './labels';
import styles from './Outreach.module.css';

export function OutreachSettings() {
  const { t } = useTranslation('outreach');
  const { locale } = useLocale();
  const labels = useOutreachLabels();
  const errors = useOutreachErrors();
  const toast = useToast();
  const rules = useOutreachRules();
  const verified = useVerifiedCountries();
  const members = useMembers();
  const addRule = useDialog<null>();
  const verify = useDialog<null>();
  const [removing, setRemoving] = useState<Rule | null>(null);
  const [unverifying, setUnverifying] = useState<VerifiedCountry | null>(null);
  const remove = useRuleCommand('/v1/commands/outreach.remove_rule');
  const unverify = useRuleCommand('/v1/commands/outreach.unverify_country');

  const ruleColumns: Column<Rule>[] = [
    {
      key: 'rule',
      header: t('columns.rule'),
      cell: (r) => (
        <span className={styles['stack']}>
          <span className={styles['ruleKey']}>{r.key}</span>
          <span className={styles['muted']}>{labels.explanation(r.key, r.explanation)}</span>
        </span>
      ),
    },
    {
      key: 'covers',
      header: t('columns.appliesTo'),
      cell: (r) => (
        <ul className={styles['covers']}>
          {labels.covers(r).map((part) => (
            <li key={part}>{part}</li>
          ))}
        </ul>
      ),
    },
    {
      key: 'kind',
      header: t('columns.kind'),
      cell: (r) => (
        <span className={styles['badges']}>
          <Badge tone={r.source === 'seeded' ? 'neutral' : 'accent'}>{t(`kind.${r.source}`)}</Badge>
          {r.permanent ? null : <Badge tone="warning">{t('kind.untilVerified')}</Badge>}
          {r.overridable ? null : <Badge tone="danger">{t('kind.noOverride')}</Badge>}
        </span>
      ),
    },
  ];

  const whoVerified = (c: VerifiedCountry) => {
    const m = members.data?.find((x) => x.userId === c.verifiedBy.id);
    return t('verifiedBy', {
      name: m === undefined ? t('someone') : displayName(m),
      date: formatDate(locale, c.verifiedAt),
    });
  };
  const countryColumns: Column<VerifiedCountry>[] = [
    { key: 'country', header: t('columns.country'), cell: (c) => labels.country(c.country) },
    {
      key: 'note',
      header: t('columns.note'),
      cell: (c) => <span className={styles['prewrap']}>{c.note}</span>,
    },
    { key: 'verified', header: t('columns.verified'), cell: whoVerified },
  ];

  const addRuleButton = (
    <Button
      onClick={() => {
        addRule.show(null);
      }}
    >
      {t('settings.addRule')}
    </Button>
  );
  const verifyButton = (
    <Button
      variant="primary"
      onClick={() => {
        verify.show(null);
      }}
    >
      {t('settings.verify')}
    </Button>
  );

  return (
    <Section id="settings-outreach" title={t('settings.title')} description={t('settings.description')}>
      <p className={styles['safetyNet']} role="note">
        {t('settings.safetyNet')}
      </p>

      <section aria-labelledby="outreach-rules" className={styles['block']}>
        <div className={styles['blockHead']}>
          <div>
            <h3 id="outreach-rules" className={styles['blockTitle']}>
              {t('settings.rulesTitle')}
            </h3>
            <p className={styles['muted']}>{t('settings.rulesText')}</p>
            {rules.data === undefined ? null : (
              <p className={styles['muted']}>
                {t('settings.ruleSet', {
                  name: rules.data.ruleSet.key,
                  version: String(rules.data.ruleSet.version),
                })}
              </p>
            )}
          </div>
          {addRuleButton}
        </div>
        {rules.isError ? <ErrorMessage error={rules.error} /> : null}
        <Table
          caption={t('settings.rulesTitle')}
          columns={ruleColumns}
          rows={rules.data?.rules ?? []}
          rowKey={(r) => `${r.source}:${r.key}`}
          loading={rules.isPending}
          rowActions={(r) =>
            r.source === 'workspace' && r.id !== undefined ? (
              <RowMenu
                name={r.key}
                actions={[
                  {
                    label: t('removeRule'),
                    onSelect: () => {
                      remove.reset();
                      setRemoving(r);
                    },
                  },
                ]}
              />
            ) : null
          }
          empty={<EmptyState headingLevel={3} title={t('settings.rulesTitle')} />}
        />
      </section>

      <section aria-labelledby="outreach-countries" className={styles['block']}>
        <div className={styles['blockHead']}>
          <div>
            <h3 id="outreach-countries" className={styles['blockTitle']}>
              {t('settings.countriesTitle')}
            </h3>
            <p className={styles['muted']}>{t('settings.countriesText')}</p>
          </div>
          {verifyButton}
        </div>
        {verified.isError ? <ErrorMessage error={verified.error} /> : null}
        <Table
          caption={t('settings.countriesTitle')}
          columns={countryColumns}
          rows={verified.data ?? []}
          rowKey={(c) => c.id}
          loading={verified.isPending}
          rowActions={(c) => (
            <RowMenu
              name={labels.country(c.country)}
              actions={[
                {
                  label: t('unverify'),
                  onSelect: () => {
                    unverify.reset();
                    setUnverifying(c);
                  },
                },
              ]}
            />
          )}
          empty={
            <EmptyState
              headingLevel={3}
              title={t('settings.noCountries')}
              description={t('settings.noCountriesText')}
              action={verifyButton}
            />
          }
        />
      </section>

      {addRule.session === 0 ? null : (
        <AddRuleDialog key={addRule.session} open={addRule.open} onOpenChange={addRule.setOpen} />
      )}
      {verify.session === 0 ? null : (
        <VerifyDialog key={verify.session} open={verify.open} onOpenChange={verify.setOpen} />
      )}
      <Confirm
        open={removing !== null}
        onOpenChange={(open) => {
          if (!open) setRemoving(null);
        }}
        title={t('removeRuleTitle', { rule: removing?.key ?? '' })}
        description={t('removeRuleText')}
        confirmLabel={t('removeRule')}
        onConfirm={() =>
          remove.mutateAsync({ body: { ruleId: removing?.id ?? '' } }).then(() => {
            toast.success(t('ruleRemoved', { rule: removing?.key ?? '' }));
          })
        }
      >
        {remove.error === null ? null : <ErrorMessage error={remove.error} messages={errors} />}
      </Confirm>
      <Confirm
        open={unverifying !== null}
        onOpenChange={(open) => {
          if (!open) setUnverifying(null);
        }}
        title={t('unverifyTitle', { country: labels.country(unverifying?.country ?? '') })}
        description={t('unverifyText', { country: labels.country(unverifying?.country ?? '') })}
        confirmLabel={t('unverify')}
        onConfirm={() =>
          unverify.mutateAsync({ body: { country: unverifying?.country ?? '' } }).then(() => {
            toast.success(t('unverified', { country: labels.country(unverifying?.country ?? '') }));
          })
        }
      >
        {unverify.error === null ? null : <ErrorMessage error={unverify.error} messages={errors} />}
      </Confirm>
    </Section>
  );
}

interface DialogState {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

/** "Verify a country": the country by name and what the admin checked (required, up to 1,000). */
function VerifyDialog({ open, onOpenChange }: DialogState) {
  const { t } = useTranslation('outreach');
  const labels = useOutreachLabels();
  const errors = useOutreachErrors();
  const toast = useToast();
  const verify = useRuleCommand('/v1/commands/outreach.verify_country');
  const [country, setCountry] = useState('');
  const [note, setNote] = useState('');
  const [tried, setTried] = useState(false);
  const problem = noteProblem(note);
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('verifyDialog.title')}
      description={t('verifyDialog.description')}
      submitLabel={t('verifyDialog.submit')}
      busy={verify.isPending}
      error={verify.error}
      errors={errors}
      onSubmit={() => {
        setTried(true);
        if (country === '' || problem !== undefined) return;
        verify.mutate(
          { body: { country, note: note.trim() } },
          {
            onSuccess: () => {
              toast.success(t('verifyDialog.done', { country: labels.country(country) }));
              onOpenChange(false);
            },
          },
        );
      }}
    >
      <CountrySelect
        label={t('verifyDialog.country')}
        noneLabel={t('verifyDialog.chooseCountry')}
        value={country}
        onChange={setCountry}
      />
      {tried && country === '' ? (
        <p role="alert" className="error">
          {t('verifyDialog.noCountry')}
        </p>
      ) : null}
      <FormField
        label={t('verifyDialog.note')}
        hint={t('verifyDialog.noteHint')}
        error={
          !tried || problem === undefined
            ? undefined
            : problem === 'required'
              ? t('verifyDialog.noteRequired')
              : t('verifyDialog.noteTooLong', { max: NOTE_MAX })
        }
      >
        <Textarea
          value={note}
          rows={3}
          aria-required="true"
          onChange={(e) => {
            setNote(e.target.value);
          }}
        />
      </FormField>
    </FormDialog>
  );
}

/** Toggles a value's presence in a list, keeping the order of `all`. */
function toggled<T>(all: readonly T[], chosen: readonly T[], value: T, on: boolean): T[] {
  return all.filter((v) => (v === value ? on : chosen.includes(v)));
}

/**
 * "Add a rule": a workspace rule that only denies (docs/assumptions/agents.md#a6): its name, the
 * countries (none: every one), channels and contact bases (none ticked: every one) and why.
 */
function AddRuleDialog({ open, onOpenChange }: DialogState) {
  const { t } = useTranslation('outreach');
  const labels = useOutreachLabels();
  const errors = useOutreachErrors();
  const toast = useToast();
  const add = useRuleCommand('/v1/commands/outreach.add_rule');
  const [key, setKey] = useState('');
  const [countries, setCountries] = useState<string[]>([]);
  const [channels, setChannels] = useState<Channel[]>([]);
  const [bases, setBases] = useState<Basis[]>([]);
  const [explanation, setExplanation] = useState('');
  const [tried, setTried] = useState(false);
  // Stable, so the memoised country picker is not re-rendered on every keystroke in the other fields.
  const addCountry = useCallback((c: string) => {
    if (c !== '') setCountries((all) => (all.includes(c) ? all : [...all, c]));
  }, []);
  const keyOk = validKey(key.trim());
  const tooLong = Array.from(explanation.trim()).length > EXPLANATION_MAX;
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      size="lg"
      title={t('ruleDialog.title')}
      description={t('ruleDialog.description')}
      submitLabel={t('ruleDialog.submit')}
      busy={add.isPending}
      error={add.error}
      errors={errors}
      onSubmit={() => {
        setTried(true);
        if (!keyOk || tooLong) return;
        const name = key.trim();
        add.mutate(
          {
            body: {
              key: name,
              ...(countries.length > 0 && { countries }),
              ...(channels.length > 0 && { channels }),
              ...(bases.length > 0 && { bases }),
              ...(explanation.trim() !== '' && { explanation: explanation.trim() }),
            },
          },
          {
            onSuccess: () => {
              toast.success(t('ruleDialog.done', { rule: name }));
              onOpenChange(false);
            },
          },
        );
      }}
    >
      <FormField
        label={t('ruleDialog.key')}
        hint={t('ruleDialog.keyHint')}
        error={tried && !keyOk ? t('ruleDialog.keyInvalid') : undefined}
      >
        <TextInput
          value={key}
          aria-required="true"
          onChange={(e) => {
            setKey(e.target.value);
          }}
        />
      </FormField>
      <fieldset className={styles['fieldset']}>
        <legend className={styles['legend']}>{t('ruleDialog.countries')}</legend>
        <p className={styles['muted']}>{t('ruleDialog.countriesHint')}</p>
        {countries.length === 0 ? null : (
          <ul className={styles['chosen']}>
            {countries.map((c) => (
              <li key={c} className={styles['chosenItem']}>
                <span>{labels.country(c)}</span>
                <IconButton
                  size="sm"
                  variant="ghost"
                  label={t('ruleDialog.removeCountry', { country: labels.country(c) })}
                  icon={<Icon.Minus size={14} />}
                  onClick={() => {
                    setCountries((all) => all.filter((x) => x !== c));
                  }}
                />
              </li>
            ))}
          </ul>
        )}
        <CountrySelect
          label={t('ruleDialog.addCountry')}
          noneLabel={t('verifyDialog.chooseCountry')}
          value=""
          onChange={addCountry}
        />
      </fieldset>
      <fieldset className={styles['fieldset']}>
        <legend className={styles['legend']}>{t('ruleDialog.channels')}</legend>
        <p className={styles['muted']}>{t('ruleDialog.channelsHint')}</p>
        <div className={styles['checks']}>
          {CHANNELS.map((c) => (
            <Checkbox
              key={c}
              label={labels.channel(c)}
              checked={channels.includes(c)}
              onCheckedChange={(on) => {
                setChannels((all) => toggled(CHANNELS, all, c, on === true));
              }}
            />
          ))}
        </div>
      </fieldset>
      <fieldset className={styles['fieldset']}>
        <legend className={styles['legend']}>{t('ruleDialog.bases')}</legend>
        <p className={styles['muted']}>{t('ruleDialog.basesHint')}</p>
        <div className={styles['checks']}>
          {BASES.map((b) => (
            <Checkbox
              key={b}
              label={labels.basis(b)}
              checked={bases.includes(b)}
              onCheckedChange={(on) => {
                setBases((all) => toggled(BASES, all, b, on === true));
              }}
            />
          ))}
        </div>
      </fieldset>
      <FormField
        label={t('ruleDialog.explanation')}
        hint={t('ruleDialog.explanationHint')}
        error={tried && tooLong ? t('ruleDialog.explanationTooLong', { max: EXPLANATION_MAX }) : undefined}
      >
        <Textarea
          value={explanation}
          rows={3}
          onChange={(e) => {
            setExplanation(e.target.value);
          }}
        />
      </FormField>
    </FormDialog>
  );
}
