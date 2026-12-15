// A person's or an organisation's relationships with the business lines the reader may see (docs/SPEC.md
// R-3.3.4, R-5.1.10): one card per line with its status, contact basis, owner, tags and the line's
// relationship fields; "Add to line" for the lines the reader may work in that the record is not in;
// each card edited (only what changed, with its version) or taken out of the line after asking.
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useCommand, useCustomFields } from '../../api/catalogue';
import type { BodyOf, Me, Schemas } from '../../api/client';
import { useAllBusinessLines, useBusinessLines, useMembers } from '../../api/queries';
import { Badge, Button, Card, FormField, Select, TextInput } from '../../ui/base';
import { DescriptionList } from '../../ui/data';
import { ErrorMessage } from '../../ui/messages';
import { Confirm, useToast } from '../../ui/overlay';
import { displayName } from '../../ui/people';
import { customFieldItems } from '../records/CustomFieldValue';
import { OwnerPicker } from '../records/OwnerPicker';
import { FormDialog, LineName, RowMenu, useDialog } from '../records/dialogs';
import {
  BASES,
  contactChanges,
  NIL_ID,
  STATUSES,
  type ContactBasis,
  type ContactKind,
  type Relationship,
  type RelationshipStatus,
} from './api';
import { CustomInputs } from './ContactFields';
import styles from './Contacts.module.css';
import { changedCustom } from './drafts';
import { useContactErrors, useContactLabels } from './labels';
import { useInvalid } from './useInvalid';

type Line = Schemas['BusinessLine'];

/** Tags typed as a comma-separated list: trimmed, blanks dropped (the server drops repeats). */
export function parseTags(text: string): string[] {
  return text
    .split(',')
    .map((t) => t.trim())
    .filter((t) => t !== '');
}

/** The lines a member may work in (R-2.6). */
export function mayWorkIn(me: Me, line: string): boolean {
  return me.access.allLines || me.access.businessLines.includes(line);
}

interface RelationshipDraft {
  line: string;
  status: RelationshipStatus;
  basis: ContactBasis;
  ownerId: string | null;
  tags: string;
  custom: Record<string, unknown>;
}

/** The text a relationship's tags are edited as. */
export function tagsText(tags: readonly string[]): string {
  return tags.join(', ');
}

/**
 * relationship.update's input: what changed, or null when nothing did. The tags are sent only when
 * their text was edited: a stored tag may hold a comma (R-3.3.4), which the text would split.
 */
export function relationshipUpdateBody(
  r: Relationship,
  d: RelationshipDraft,
): BodyOf<'/v1/commands/relationship.update'> | null {
  const tags = parseTags(d.tags);
  const tagsEdited = d.tags !== tagsText(r.tags) && JSON.stringify(tags) !== JSON.stringify(r.tags);
  const custom = changedCustom(r.custom, d.custom);
  const body: BodyOf<'/v1/commands/relationship.update'> = {
    relationshipId: r.id,
    ...(d.status !== r.status && { status: d.status }),
    ...(d.basis !== r.contactBasis && { contactBasis: d.basis }),
    ...(d.ownerId !== (r.ownerId ?? null) && { ownerId: d.ownerId ?? NIL_ID }),
    ...(tagsEdited && { tags }),
    ...(Object.keys(custom).length > 0 && { custom }),
  };
  return Object.keys(body).length > 1 ? body : null;
}

interface PanelProps {
  kind: ContactKind;
  recordId: string;
  relationships: readonly Relationship[];
  me: Me;
  readOnly: boolean;
}

export function Relationships({ kind, recordId, relationships, me, readOnly }: PanelProps) {
  const { t } = useTranslation('shell');
  const lines = useAllBusinessLines();
  const inUse = useBusinessLines();
  const adding = useDialog<null>();
  const known = lines.data ?? [];
  const addable = (inUse.data ?? []).filter(
    (l) => mayWorkIn(me, l.id) && !relationships.some((r) => r.businessLineId === l.id),
  );
  return (
    <section aria-labelledby="contact-relationships" className={styles['panel']}>
      <div className={styles['panelHead']}>
        <h2 id="contact-relationships" className={styles['panelTitle']}>
          {t('contacts.relationships.title')}
        </h2>
        {readOnly || addable.length === 0 ? null : (
          <Button
            size="sm"
            onClick={() => {
              adding.show(null);
            }}
          >
            {t('contacts.relationships.add')}
          </Button>
        )}
      </div>
      {relationships.length === 0 ? (
        <p className={styles['muted']}>{t('contacts.relationships.none')}</p>
      ) : null}
      {relationships.map((r) => (
        <RelationshipCard
          key={r.id}
          relationship={r}
          line={known.find((l) => l.id === r.businessLineId)}
          me={me}
          readOnly={readOnly}
        />
      ))}
      <AddRelationship
        key={adding.session}
        kind={kind}
        recordId={recordId}
        lines={addable}
        me={me}
        open={adding.open}
        onOpenChange={adding.setOpen}
      />
    </section>
  );
}

function RelationshipCard({
  relationship: r,
  line,
  me,
  readOnly,
}: {
  relationship: Relationship;
  line: Line | undefined;
  me: Me;
  readOnly: boolean;
}) {
  const { t } = useTranslation('shell');
  const labels = useContactLabels();
  const errors = useContactErrors();
  const toast = useToast();
  const members = useMembers();
  const fields = useCustomFields('relationship', r.businessLineId);
  const editing = useDialog<null>();
  const [removing, setRemoving] = useState(false);
  const remove = useCommand('/v1/commands/relationship.delete', contactChanges);
  const owner = members.data?.find((m) => m.userId === r.ownerId);
  const lineName = line?.name ?? t('common:records.unknownRecord');
  const canChange = !readOnly && mayWorkIn(me, r.businessLineId) && line?.archivedAt === undefined;
  return (
    <Card className={styles['panel']}>
      <div className={styles['panelHead']}>
        <h3 className={styles['panelTitle']}>
          <LineName line={line} />
        </h3>
        {canChange ? (
          <RowMenu
            name={lineName}
            actions={[
              {
                label: t('contacts.relationships.edit'),
                onSelect: () => {
                  editing.show(null);
                },
              },
              {
                label: t('contacts.relationships.remove'),
                onSelect: () => {
                  setRemoving(true);
                },
              },
            ]}
          />
        ) : null}
      </div>
      <DescriptionList
        layout="stacked"
        items={[
          {
            key: 'status',
            term: t('contacts.relationships.status'),
            details: (
              <Badge tone={r.status === 'do_not_contact' ? 'danger' : 'neutral'}>
                {labels.status(r.status)}
              </Badge>
            ),
          },
          { key: 'basis', term: t('contacts.relationships.basis'), details: labels.basis(r.contactBasis) },
          {
            key: 'owner',
            term: t('contacts.relationships.owner'),
            details: owner === undefined ? t('common:records.owner.none') : displayName(owner),
          },
          {
            key: 'tags',
            term: t('contacts.relationships.tags'),
            details:
              r.tags.length === 0 ? (
                <span className={styles['muted']}>{t('common:records.empty')}</span>
              ) : (
                <span className={styles['badges']}>
                  {r.tags.map((tag) => (
                    <Badge key={tag}>{tag}</Badge>
                  ))}
                </span>
              ),
          },
          ...customFieldItems(fields.data ?? [], r.custom),
        ]}
      />
      {editing.session === 0 ? null : (
        <EditRelationship
          key={editing.session}
          relationship={r}
          lineName={lineName}
          currency={line?.defaultCurrency ?? ''}
          open={editing.open}
          onOpenChange={editing.setOpen}
        />
      )}
      <Confirm
        open={removing}
        onOpenChange={(next) => {
          setRemoving(next);
          if (!next) remove.reset();
        }}
        title={t('contacts.relationships.removeTitle', { line: lineName })}
        description={t('contacts.relationships.removeText')}
        confirmLabel={t('contacts.relationships.remove')}
        onConfirm={() =>
          remove.mutateAsync({ body: { relationshipId: r.id }, version: r.version }).then(() => {
            toast.success(t('contacts.relationships.removed', { line: lineName }));
          })
        }
      >
        {remove.error === null ? null : <ErrorMessage error={remove.error} messages={errors} />}
      </Confirm>
    </Card>
  );
}

/** Status, basis, owner and tags: the fields both dialogs share. */
function RelationshipFields({
  draft,
  onChange,
}: {
  draft: RelationshipDraft;
  onChange: (d: RelationshipDraft) => void;
}) {
  const { t } = useTranslation('shell');
  const labels = useContactLabels();
  return (
    <>
      <FormField label={t('contacts.relationships.status')}>
        <Select
          options={STATUSES.map((s) => ({ value: s, label: labels.status(s) }))}
          value={draft.status}
          onValueChange={(next) => {
            onChange({ ...draft, status: STATUSES.find((s) => s === next) ?? draft.status });
          }}
        />
      </FormField>
      <FormField label={t('contacts.relationships.basis')} hint={t('contacts.relationships.basisHint')}>
        <Select
          options={BASES.map((b) => ({ value: b, label: labels.basis(b) }))}
          value={draft.basis}
          onValueChange={(next) => {
            onChange({ ...draft, basis: BASES.find((b) => b === next) ?? draft.basis });
          }}
        />
      </FormField>
      <OwnerPicker
        label={t('contacts.relationships.owner')}
        value={draft.ownerId}
        line={draft.line === '' ? undefined : draft.line}
        onChange={(ownerId) => {
          onChange({ ...draft, ownerId });
        }}
      />
      <FormField label={t('contacts.relationships.tags')} hint={t('contacts.relationships.tagsHint')}>
        <TextInput
          value={draft.tags}
          maxLength={2600}
          onChange={(e) => {
            onChange({ ...draft, tags: e.target.value });
          }}
        />
      </FormField>
    </>
  );
}

function AddRelationship({
  kind,
  recordId,
  lines,
  me,
  open,
  onOpenChange,
}: {
  kind: ContactKind;
  recordId: string;
  lines: readonly Line[];
  me: Me;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const { t } = useTranslation('shell');
  const errors = useContactErrors();
  const toast = useToast();
  const create = useCommand('/v1/commands/relationship.create', contactChanges);
  const invalid = useInvalid();
  // A new relationship is a prospect with a cold basis unless chosen otherwise (crm-core#a10, #a47).
  const [draft, setDraft] = useState<RelationshipDraft>(() => ({
    line: lines.length === 1 ? (lines[0]?.id ?? '') : '',
    status: 'prospect',
    basis: 'cold',
    ownerId: mayWorkIn(me, lines[0]?.id ?? '') ? me.user.id : null,
    tags: '',
    custom: {},
  }));
  const line = lines.find((l) => l.id === draft.line);
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('contacts.relationships.addTitle')}
      submitLabel={t('contacts.relationships.addSubmit')}
      busy={create.isPending}
      error={create.error}
      errors={errors}
      onSubmit={() => {
        if (draft.line === '' || invalid.any) return;
        const tags = parseTags(draft.tags);
        const custom = Object.fromEntries(Object.entries(draft.custom).filter(([, v]) => v !== null));
        create.mutate(
          {
            body: {
              businessLineId: draft.line,
              ...(kind === 'person' ? { personId: recordId } : { organisationId: recordId }),
              status: draft.status,
              contactBasis: draft.basis,
              ...(draft.ownerId !== null && { ownerId: draft.ownerId }),
              ...(tags.length > 0 && { tags }),
              ...(Object.keys(custom).length > 0 && { custom }),
            },
          },
          {
            onSuccess: () => {
              toast.success(t('contacts.relationships.added', { line: line?.name ?? '' }));
              onOpenChange(false);
            },
          },
        );
      }}
    >
      <FormField label={t('contacts.relationships.line')}>
        <Select
          required
          options={lines.map((l) => ({ value: l.id, label: l.name }))}
          value={draft.line}
          placeholder={t('contacts.relationships.lineChoose')}
          onValueChange={(next) => {
            // The old line's inputs go away with their values, and so does what they said was invalid.
            setDraft({ ...draft, line: next, custom: {} });
            invalid.reset();
          }}
        />
      </FormField>
      <RelationshipFields draft={draft} onChange={setDraft} />
      {draft.line === '' ? null : (
        <CustomInputs
          key={draft.line}
          entity="relationship"
          line={draft.line}
          values={draft.custom}
          currency={line?.defaultCurrency ?? ''}
          onChange={(custom, key, valid) => {
            setDraft({ ...draft, custom });
            invalid.set(key, valid);
          }}
        />
      )}
    </FormDialog>
  );
}

function EditRelationship({
  relationship: r,
  lineName,
  currency,
  open,
  onOpenChange,
}: {
  relationship: Relationship;
  lineName: string;
  currency: string;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const { t } = useTranslation('shell');
  const errors = useContactErrors();
  const toast = useToast();
  const update = useCommand('/v1/commands/relationship.update', contactChanges);
  const invalid = useInvalid();
  const [draft, setDraft] = useState<RelationshipDraft>(() => ({
    line: r.businessLineId,
    status: r.status,
    basis: r.contactBasis,
    ownerId: r.ownerId ?? null,
    tags: tagsText(r.tags),
    custom: { ...r.custom },
  }));
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('contacts.relationships.editTitle', { line: lineName })}
      submitLabel={t('common:save')}
      busy={update.isPending}
      error={update.error}
      errors={errors}
      onSubmit={() => {
        if (invalid.any) return;
        const body = relationshipUpdateBody(r, draft);
        if (body === null) {
          onOpenChange(false);
          return;
        }
        update.mutate(
          { body, version: r.version },
          {
            onSuccess: () => {
              toast.success(t('contacts.relationships.saved', { line: lineName }));
              onOpenChange(false);
            },
          },
        );
      }}
    >
      <RelationshipFields draft={draft} onChange={setDraft} />
      <CustomInputs
        entity="relationship"
        line={r.businessLineId}
        values={draft.custom}
        currency={currency}
        onChange={(custom, key, valid) => {
          setDraft({ ...draft, custom });
          invalid.set(key, valid);
        }}
      />
    </FormDialog>
  );
}
