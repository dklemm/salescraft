// "Log touch" (docs/SPEC.md R-3.11.4, R-5.1.21): an email, call, LinkedIn message or SMS sent to a person
// or an organisation, recorded as one touch.log. From a list's row the list and its line are given and
// the list's channel comes first; from a person's or an organisation's page the line is the switcher's
// (else the first) and a list of the line may be named; from a lead's drawer the line is the lead's.
// With a list, a member to be contacted becomes contacted (docs/assumptions/inbound.md#a14), which the
// toast says. The summary is checked as the server checks it before anything is sent. A touch the outreach
// rules refuse says which rule and why, and offers the override: a written reason and "Log anyway"
// (features/outreach/Override.tsx; docs/SPEC.md R-5.1.25).
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useBusinessLines } from '../../api/queries';
import { Button, FormField, Select, Textarea, type ButtonVariant } from '../../ui/base';
import { useErrorText } from '../../ui/messages';
import { useToast } from '../../ui/overlay';
import { useOutreachCommand } from '../outreach/api';
import { useOverride } from '../outreach/Override';
import { FormDialog, LineName } from '../records/dialogs';
import { useSelectedLine, useStartLine } from '../shell/selectedLine';
import {
  CHANNELS,
  SUMMARY_MAX,
  summaryProblem,
  touchChanges,
  useProspectLists,
  type Channel,
  type ProspectList,
} from './api';
import { REGISTERED_TYPES, useListErrors, useListLabels } from './labels';
import styles from './Lists.module.css';

/** Whom the touch reached. */
export interface TouchTarget {
  kind: 'person' | 'organisation';
  id: string;
  name: string;
}

export interface LogTouchProps {
  target: TouchTarget;
  /** The touch's line when it is fixed (a lead's line); else the dialog offers the lines. */
  line?: string | undefined;
  /** The list the target is a member of (a list's row): its line and channel come with it. */
  list?: Pick<ProspectList, 'id' | 'name' | 'channel' | 'businessLineId'> | undefined;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

const NO_LIST = '-';

export function LogTouchDialog({ target, line: fixedLine, list, open, onOpenChange }: LogTouchProps) {
  const { t } = useTranslation('lists');
  const toast = useToast();
  const labels = useListLabels();
  const listErrors = useListErrors();
  const errorText = useErrorText();
  const lines = useBusinessLines();
  const selected = useSelectedLine();
  const log = useOutreachCommand('/v1/commands/touch.log', touchChanges);
  const override = useOverride(log);
  const fixed = list?.businessLineId ?? fixedLine;
  const [chosenLine, setChosenLine] = useState<string | null>(null);
  const startLine = useStartLine(selected.line);
  const line = fixed ?? chosenLine ?? startLine;
  const [channel, setChannel] = useState<Channel>(list?.channel ?? 'email');
  const [chosenList, setChosenList] = useState<string>(NO_LIST);
  // Lists to name are offered only where none is given and the line is the reader's choice.
  const pick = list === undefined && line !== '';
  const offered = useProspectLists(line, false, pick);
  const lineLists = pick ? (offered.data ?? []).filter((l) => l.businessLineId === line) : [];
  const listId = list?.id ?? (lineLists.some((l) => l.id === chosenList) ? chosenList : undefined);
  // The clash names the labels the server gives the channel's own activity type (R-3.11.4).
  // Only this dialog meets the clash, and only it knows the channel, so only it maps the code.
  const registered = REGISTERED_TYPES[channel];
  const errors = {
    ...listErrors,
    ...(registered !== undefined && {
      activity_type_label_taken: t('errors.typeLabelTaken', { label: registered.label, key: registered.key }),
    }),
  };
  const [summary, setSummary] = useState('');
  const [tried, setTried] = useState(false);
  const problem = summaryProblem(summary);
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('touch.title', { name: target.name })}
      description={t('touch.description')}
      submitLabel={
        override.denial?.overridable === true ? t('outreach:override.logAnyway') : t('touch.submit')
      }
      busy={log.isPending}
      error={override.error}
      errors={errors}
      onSubmit={() => {
        setTried(true);
        if (problem !== undefined || line === '' || !override.ready()) return;
        log.mutate(
          {
            body: {
              businessLineId: line,
              channel,
              summary,
              ...(target.kind === 'person' ? { personId: target.id } : { organisationId: target.id }),
              ...(listId !== undefined && { listId }),
              ...override.body,
            },
          },
          {
            onSuccess: (touch) => {
              toast.success(
                touch.changes.length > 0
                  ? t('touch.doneMoved', { name: target.name })
                  : t('touch.done', { name: target.name }),
              );
              onOpenChange(false);
            },
          },
        );
      }}
    >
      {fixed === undefined ? (
        <FormField
          label={t('touch.line')}
          // No line to log the touch in: the reader works in none, or the lines could not be read.
          error={
            lines.isError
              ? errorText(lines.error)
              : tried && line === '' && lines.isSuccess
                ? t('touch.noLine')
                : undefined
          }
        >
          <Select
            value={line}
            disabled={lines.isPending}
            options={(lines.data ?? []).map((l) => ({ value: l.id, label: l.name }))}
            onValueChange={(value) => {
              setChosenLine(value);
              setChosenList(NO_LIST);
              override.reset();
            }}
          />
        </FormField>
      ) : (
        <p className={styles['fixed']}>
          <span className={styles['muted']}>{t('touch.line')}</span>{' '}
          {lines.data === undefined ? null : <LineName line={lines.data.find((l) => l.id === fixed)} />}
          {list === undefined ? null : (
            <>
              {' · '}
              <span className={styles['muted']}>{t('touch.list')}</span> <span>{list.name}</span>
            </>
          )}
        </p>
      )}
      <FormField label={t('touch.channel')}>
        <Select
          value={channel}
          options={CHANNELS.map((c) => ({ value: c, label: labels.channel(c) }))}
          onValueChange={(value) => {
            setChannel(CHANNELS.find((c) => c === value) ?? 'email');
            override.reset();
          }}
        />
      </FormField>
      {list === undefined && lineLists.length > 0 ? (
        <FormField label={t('touch.list')} hint={t('touch.listHint')}>
          <Select
            value={listId ?? NO_LIST}
            options={[
              { value: NO_LIST, label: t('touch.noList') },
              ...lineLists.map((l) => ({ value: l.id, label: l.name })),
            ]}
            onValueChange={setChosenList}
          />
        </FormField>
      ) : null}
      <FormField
        label={t('touch.summary')}
        hint={t('touch.summaryHint')}
        error={
          tried && problem !== undefined ? t(`touch.problem.${problem}`, { max: SUMMARY_MAX }) : undefined
        }
      >
        <Textarea
          value={summary}
          rows={5}
          aria-required="true"
          onChange={(e) => {
            setSummary(e.target.value);
          }}
        />
      </FormField>
      {override.fields}
    </FormDialog>
  );
}

/** "Log touch" as a button that opens the dialog, each opening starting afresh. */
export function LogTouchButton({
  variant = 'secondary',
  disabled,
  ...props
}: Omit<LogTouchProps, 'open' | 'onOpenChange'> & {
  variant?: ButtonVariant;
  disabled?: boolean;
}) {
  const { t } = useTranslation('lists');
  const [state, setState] = useState({ open: false, session: 0 });
  return (
    <>
      <Button
        variant={variant}
        disabled={disabled}
        onClick={() => {
          setState((s) => ({ open: true, session: s.session + 1 }));
        }}
      >
        {t('touch.open')}
      </Button>
      {state.session === 0 ? null : (
        <LogTouchDialog
          key={state.session}
          {...props}
          open={state.open}
          onOpenChange={(open) => {
            setState((s) => ({ ...s, open }));
          }}
        />
      )}
    </>
  );
}
