// A deal's own fields as one form, shared by "New deal" and "Edit deal" (docs/SPEC.md R-3.6.1, R-3.6.2):
// title, organisation, owner, expected close date, tags and the deal custom fields of the workspace and
// the line; and the commands' inputs from it: a new deal's, and an edit's with only what changed.
import { useTranslation } from 'react-i18next';

import { useCustomFields } from '../../api/catalogue';
import type { BodyOf } from '../../api/client';
import { FormField, TextInput } from '../../ui/base';
import { changedCustom, NIL_ID, parseTags } from '../records/updates';
import { CustomFieldInput } from '../records/CustomFieldInput';
import { OwnerPicker } from '../records/OwnerPicker';
import { RecordPicker } from '../records/RecordPicker';
import type { Deal } from './api';
import { DateInput } from './MotionForm';

/** The most characters a deal's title has (R-3.6.1). */
export const TITLE_MAX = 200;

export interface DealDraft {
  title: string;
  organisationId: string | null;
  ownerId: string | null;
  expectedCloseDate: string | undefined;
  /** The tags as typed: comma-separated. */
  tags: string;
  custom: Record<string, unknown>;
}

/** The draft of a deal as it is. */
export function dealDraft(d: Deal): DealDraft {
  return {
    title: d.title,
    organisationId: d.organisationId ?? null,
    ownerId: d.ownerId ?? null,
    expectedCloseDate: d.expectedCloseDate,
    tags: d.tags.join(', '),
    custom: { ...d.custom },
  };
}

/** The draft of a new deal: owned by the person creating it (R-3.6.1). */
export function newDealDraft(ownerId: string | null): DealDraft {
  return { title: '', organisationId: null, ownerId, expectedCloseDate: undefined, tags: '', custom: {} };
}

/** deal.update's input with only what changed, or null when nothing did (R-3.6.2). */
export function dealUpdateBody(d: Deal, draft: DealDraft): BodyOf<'/v1/commands/deal.update'> | null {
  const title = draft.title.trim();
  const tags = parseTags(draft.tags);
  const custom = changedCustom(d.custom, draft.custom);
  const body: BodyOf<'/v1/commands/deal.update'> = {
    dealId: d.id,
    ...(title !== d.title && { title }),
    ...(draft.organisationId !== (d.organisationId ?? null) && {
      organisationId: draft.organisationId ?? NIL_ID,
    }),
    ...(draft.ownerId !== (d.ownerId ?? null) && { ownerId: draft.ownerId ?? NIL_ID }),
    ...(draft.expectedCloseDate !== d.expectedCloseDate && {
      expectedCloseDate: draft.expectedCloseDate ?? '',
    }),
    ...(JSON.stringify(tags) !== JSON.stringify(d.tags) && { tags }),
    ...(Object.keys(custom).length > 0 && { custom }),
  };
  return Object.keys(body).length > 1 ? body : null;
}

/** deal.create's fields from a new deal's draft (the pipeline, stage and motion are the caller's). */
export function dealCreateFields(draft: DealDraft) {
  const tags = parseTags(draft.tags);
  const custom = Object.fromEntries(Object.entries(draft.custom).filter(([, v]) => v !== null));
  return {
    title: draft.title.trim(),
    ...(draft.organisationId !== null && { organisationId: draft.organisationId }),
    ...(draft.ownerId !== null && { ownerId: draft.ownerId }),
    ...(draft.expectedCloseDate !== undefined && { expectedCloseDate: draft.expectedCloseDate }),
    ...(tags.length > 0 && { tags }),
    ...(Object.keys(custom).length > 0 && { custom }),
  };
}

interface DealFieldsProps {
  draft: DealDraft;
  onChange: (draft: DealDraft) => void;
  onValidity: (key: string, valid: boolean) => void;
  /** The deal's line: who may own it and which custom fields it has. */
  line: string;
  /** The currency a new custom money value takes: the deal's. */
  currency: string;
  /** The title must be given: said once the form was tried. */
  titleMissing: boolean;
}

export function DealFields({ draft, onChange, onValidity, line, currency, titleMissing }: DealFieldsProps) {
  const { t } = useTranslation('deals');
  const fields = useCustomFields('deal', line);
  return (
    <>
      <FormField label={t('fields.title')} error={titleMissing ? t('fields.titleRequired') : undefined}>
        <TextInput
          value={draft.title}
          aria-required="true"
          maxLength={TITLE_MAX}
          onChange={(e) => {
            onChange({ ...draft, title: e.target.value });
          }}
        />
      </FormField>
      <RecordPicker
        kind="organisation"
        label={t('fields.organisation')}
        value={draft.organisationId}
        onChange={(organisationId) => {
          onChange({ ...draft, organisationId });
        }}
      />
      <OwnerPicker
        label={t('fields.owner')}
        line={line}
        value={draft.ownerId}
        onChange={(ownerId) => {
          onChange({ ...draft, ownerId });
        }}
      />
      <DateInput
        label={t('fields.expectedClose')}
        value={draft.expectedCloseDate}
        onChange={(expectedCloseDate, valid) => {
          onValidity('expectedCloseDate', valid);
          if (valid) onChange({ ...draft, expectedCloseDate });
        }}
      />
      <FormField label={t('fields.tags')} hint={t('fields.tagsHint')}>
        <TextInput
          value={draft.tags}
          onChange={(e) => {
            onChange({ ...draft, tags: e.target.value });
          }}
        />
      </FormField>
      {(fields.data ?? []).map((field) => (
        <CustomFieldInput
          key={field.key}
          field={field}
          value={draft.custom[field.key] ?? null}
          currency={currency}
          onChange={(value, valid) => {
            onValidity(`custom.${field.key}`, valid);
            onChange({ ...draft, custom: { ...draft.custom, [field.key]: value } });
          }}
        />
      ))}
    </>
  );
}
