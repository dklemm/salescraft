// The list commands' dialogs (docs/SPEC.md R-3.11.1 to R-3.11.3, R-5.1.21): "New list" (a name, the line,
// the channel it is worked on and a description; one prospect_list.create, then the list opens), "Add
// members" (people and organisations found by name, gathered, then one prospect_list.add_members naming
// the list's line and channel as read), and "Change status" (a status for the chosen members; Excluded
// asks why; one prospect_list.set_member_status per 500 members).
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useCommand, useRecordName } from '../../api/catalogue';
import { useBusinessLines } from '../../api/queries';
import { useRouter } from '../../app/router';
import { Button, FormField, Icon, IconButton, Select, Textarea, TextInput } from '../../ui/base';
import { useToast } from '../../ui/overlay';
import { useOutreachCommand } from '../outreach/api';
import { useOverride } from '../outreach/Override';
import { FormDialog } from '../records/dialogs';
import { RecordPicker } from '../records/RecordPicker';
import { useStartLine } from '../shell/selectedLine';
import {
  BATCH,
  batches,
  CHANNELS,
  DESCRIPTION_MAX,
  listChanges,
  listPath,
  MEMBER_STATUSES,
  NAME_MAX,
  REASON_MAX,
  type Channel,
  type MemberStatus,
  type ProspectList,
} from './api';
import { useListErrors, useListLabels } from './labels';
import styles from './Lists.module.css';

interface DialogState {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

/** "New list": opens the new list's page once the server made it. */
export function NewListDialog({ line: selected, open, onOpenChange }: DialogState & { line: string }) {
  const { t } = useTranslation('lists');
  const toast = useToast();
  const labels = useListLabels();
  const errors = useListErrors();
  const lines = useBusinessLines();
  const { navigate } = useRouter();
  const create = useCommand('/v1/commands/prospect_list.create', listChanges);
  const [chosen, setChosen] = useState<string | null>(null);
  const startLine = useStartLine(selected);
  const line = chosen ?? startLine;
  const [name, setName] = useState('');
  const [channel, setChannel] = useState<Channel>('email');
  const [description, setDescription] = useState('');
  const [tried, setTried] = useState(false);
  const trimmed = name.trim();
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('new.title')}
      description={t('new.description')}
      submitLabel={t('new.submit')}
      busy={create.isPending}
      error={create.error}
      errors={errors}
      onSubmit={() => {
        setTried(true);
        if (trimmed === '' || line === '') return;
        const text = description.trim();
        create.mutate(
          {
            body: {
              businessLineId: line,
              name: trimmed,
              channel,
              ...(text !== '' && { description: text }),
            },
          },
          {
            onSuccess: (list) => {
              toast.success(t('new.done', { name: list.name }));
              onOpenChange(false);
              navigate(listPath(list.id));
            },
          },
        );
      }}
    >
      <FormField label={t('new.name')} error={tried && trimmed === '' ? t('new.nameRequired') : undefined}>
        <TextInput
          value={name}
          maxLength={NAME_MAX}
          autoComplete="off"
          aria-required="true"
          onChange={(e) => {
            setName(e.target.value);
          }}
        />
      </FormField>
      <FormField label={t('new.line')}>
        <Select
          value={line}
          disabled={lines.isPending}
          options={(lines.data ?? []).map((l) => ({ value: l.id, label: l.name }))}
          onValueChange={setChosen}
        />
      </FormField>
      <FormField label={t('new.channel')} hint={t('new.channelHint')}>
        <Select
          value={channel}
          options={CHANNELS.map((c) => ({ value: c, label: labels.channel(c) }))}
          onValueChange={(value) => {
            setChannel(CHANNELS.find((c) => c === value) ?? 'email');
          }}
        />
      </FormField>
      <FormField label={t('new.descriptionLabel')}>
        <Textarea
          value={description}
          maxLength={DESCRIPTION_MAX}
          rows={3}
          onChange={(e) => {
            setDescription(e.target.value);
          }}
        />
      </FormField>
    </FormDialog>
  );
}

interface Chosen {
  kind: 'person' | 'organisation';
  id: string;
}

/** One person or organisation chosen to add, by name, with a button that takes it off again. */
function ChosenItem({ item, onRemove }: { item: Chosen; onRemove: () => void }) {
  const { t } = useTranslation('lists');
  const name = useRecordName(item.kind, item.id);
  const shown = name.data ?? t('common:loading');
  return (
    <li className={styles['chosenItem']}>
      <span className={styles['data']}>
        {shown} <span className={styles['muted']}>{t(`kind.${item.kind}`)}</span>
      </span>
      <IconButton
        size="sm"
        variant="ghost"
        label={t('add.unchoose', { name: shown })}
        icon={<Icon.Minus size={16} />}
        onClick={onRemove}
      />
    </li>
  );
}

/**
 * Which chosen member the rules refused (a batch is refused naming its first target denied, R-3.14.4),
 * with a button to take them off, and, where the refusal may be overridden for a batch of more than one,
 * that the one reason covers every chosen member (assumed 2026-12-16, not confirmed;
 * docs/assumptions/agents.md).
 */
function RefusedMember({
  refused,
  count,
  overridable,
  onRemove,
}: {
  refused: Chosen | undefined;
  count: number;
  overridable: boolean;
  onRemove: (item: Chosen) => void;
}) {
  const { t } = useTranslation('lists');
  const name = useRecordName(refused?.kind ?? 'person', refused?.id ?? null);
  const shown = name.data;
  return (
    <>
      {refused === undefined || shown === undefined ? null : (
        <p className={styles['refused']}>
          {t('add.refusedFor', { name: shown })}{' '}
          <Button
            size="sm"
            variant="secondary"
            onClick={() => {
              onRemove(refused);
            }}
          >
            {t('add.unchoose', { name: shown })}
          </Button>
        </p>
      )}
      {overridable && count > 1 ? <p className={styles['muted']}>{t('add.covers', { count })}</p> : null}
    </>
  );
}

/** "Add members": people and organisations gathered one by one, then added in one command. */
export function AddMembersDialog({
  list,
  open,
  onOpenChange,
}: DialogState & { list: Pick<ProspectList, 'id' | 'name' | 'businessLineId' | 'channel'> }) {
  const { t } = useTranslation('lists');
  const toast = useToast();
  const errors = useListErrors();
  const add = useOutreachCommand('/v1/commands/prospect_list.add_members', listChanges);
  const override = useOverride(add);
  const [chosen, setChosen] = useState<Chosen[]>([]);
  const [tried, setTried] = useState(false);
  const choose = (kind: Chosen['kind']) => (id: string | null) => {
    if (id === null) return;
    setChosen((c) => (c.some((x) => x.kind === kind && x.id === id) ? c : [...c, { kind, id }]));
    override.reset();
  };
  const ids = (kind: Chosen['kind']) => chosen.filter((c) => c.kind === kind).map((c) => c.id);
  const tooMany = chosen.length > BATCH;
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('add.title', { name: list.name })}
      description={t('add.description')}
      submitLabel={
        override.denial?.overridable === true
          ? t('outreach:override.addAnyway')
          : t('add.submit', { count: chosen.length })
      }
      busy={add.isPending}
      error={override.error}
      errors={errors}
      onSubmit={() => {
        setTried(true);
        if (chosen.length === 0 || tooMany || !override.ready()) return;
        const personIds = ids('person');
        const organisationIds = ids('organisation');
        add.mutate(
          {
            body: {
              listId: list.id,
              businessLineId: list.businessLineId,
              channel: list.channel,
              ...(personIds.length > 0 && { personIds }),
              ...(organisationIds.length > 0 && { organisationIds }),
              ...override.body,
            },
          },
          {
            onSuccess: (answer) => {
              toast.success(t('add.done', { added: answer.added.length, already: answer.alreadyMembers }));
              onOpenChange(false);
            },
          },
        );
      }}
    >
      <RecordPicker kind="person" label={t('add.person')} value={null} onChange={choose('person')} />
      <RecordPicker
        kind="organisation"
        label={t('add.organisation')}
        value={null}
        onChange={choose('organisation')}
      />
      {chosen.length === 0 ? (
        <p className={styles['muted']}>{t('add.none')}</p>
      ) : (
        <ul className={styles['chosen']} aria-label={t('add.chosen')}>
          {chosen.map((c) => (
            <ChosenItem
              key={`${c.kind}-${c.id}`}
              item={c}
              onRemove={() => {
                setChosen((all) => all.filter((x) => x !== c));
                override.reset();
              }}
            />
          ))}
        </ul>
      )}
      {tried && chosen.length === 0 ? (
        <p role="alert" className="error">
          {t('add.required')}
        </p>
      ) : null}
      {tooMany ? (
        <p role="alert" className="error">
          {t('add.tooMany', { max: BATCH })}
        </p>
      ) : null}
      {override.fields}
      {override.denial === null ? null : (
        <RefusedMember
          refused={chosen.find(
            (c) =>
              (c.kind === 'person' && c.id === override.denial?.personId) ||
              (c.kind === 'organisation' && c.id === override.denial?.organisationId),
          )}
          count={chosen.length}
          overridable={override.denial.overridable}
          onRemove={(item) => {
            setChosen((all) => all.filter((x) => x !== item));
            override.reset();
          }}
        />
      )}
    </FormDialog>
  );
}

/** "Change status" of the chosen members; Excluded needs a reason (R-3.11.3). */
export function StatusDialog({
  list,
  memberIds,
  open,
  onOpenChange,
  onDone,
}: DialogState & {
  list: Pick<ProspectList, 'id' | 'name'>;
  memberIds: readonly string[];
  onDone: () => void;
}) {
  const { t } = useTranslation('lists');
  const toast = useToast();
  const labels = useListLabels();
  // A member gone from the list (another reader removed it): reload, not the touch's advice.
  const errors = { ...useListErrors(), prospect_list_member_not_found: t('errors.memberGone') };
  const set = useCommand('/v1/commands/prospect_list.set_member_status', listChanges);
  const [status, setStatus] = useState<MemberStatus | ''>('');
  const [reason, setReason] = useState('');
  const [tried, setTried] = useState(false);
  const [busy, setBusy] = useState(false);
  const why = reason.trim();
  const reasonMissing = status === 'excluded' && why === '';
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('bulk.title', { count: memberIds.length })}
      description={t('bulk.description', { name: list.name })}
      submitLabel={t('bulk.submit')}
      busy={busy}
      error={set.error}
      errors={errors}
      onSubmit={() => {
        setTried(true);
        if (status === '' || reasonMissing) return;
        setBusy(true);
        // One command per batch, one after another: a refusal stops the rest and is said in the dialog.
        const run = async () => {
          let changed = 0;
          for (const ids of batches(memberIds)) {
            const answer = await set.mutateAsync({
              body: {
                listId: list.id,
                memberIds: ids,
                status,
                ...(status === 'excluded' && { excludedReason: why }),
              },
            });
            changed += answer.changed.length;
          }
          return changed;
        };
        run()
          .then((changed) => {
            toast.success(t('bulk.done', { count: changed, status: labels.status(status) }));
            onDone();
            onOpenChange(false);
          })
          .catch(() => undefined) // said in the dialog (set.error)
          .finally(() => {
            setBusy(false);
          });
      }}
    >
      <FormField
        label={t('bulk.status')}
        error={tried && status === '' ? t('bulk.statusRequired') : undefined}
      >
        <Select
          value={status}
          placeholder={t('bulk.statusChoose')}
          aria-required="true"
          options={MEMBER_STATUSES.map((s) => ({ value: s, label: labels.status(s) }))}
          onValueChange={(value) => {
            setStatus(MEMBER_STATUSES.find((s) => s === value) ?? '');
          }}
        />
      </FormField>
      {status === 'excluded' ? (
        <FormField
          label={t('bulk.reason')}
          hint={t('bulk.reasonHint')}
          error={tried && reasonMissing ? t('bulk.reasonRequired') : undefined}
        >
          <TextInput
            value={reason}
            maxLength={REASON_MAX}
            aria-required="true"
            onChange={(e) => {
              setReason(e.target.value);
            }}
          />
        </FormField>
      ) : null}
    </FormDialog>
  );
}
