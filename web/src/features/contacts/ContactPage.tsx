// A person's or an organisation's page (docs/proposals/crm-core.md §3.5, docs/SPEC.md R-5.1.10): the
// header with "Log touch" (R-3.11.4, R-5.1.21), Edit and a menu (Merge with…, Delete); a deleted record says so, with Restore unless it
// was merged (then it links to the record it became); beside the main column its details, who works
// where, its relationships per line and its deals; in the main column the composer and the timeline.
import { useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { useCommand } from '../../api/catalogue';
import type { Me } from '../../api/client';
import { useMembers } from '../../api/queries';
import { Link } from '../../app/router';
import { countryName, formatDate, formatList } from '../../i18n/format';
import { useLocale } from '../../i18n/useLocale';
import { Badge, Button, Card, Icon, IconButton } from '../../ui/base';
import { DescriptionList, PageHeader, type Description } from '../../ui/data';
import { ErrorMessage } from '../../ui/messages';
import { Confirm, Menu, MenuItem, useToast } from '../../ui/overlay';
import { displayName } from '../../ui/people';
import { useCustomFields } from '../../api/catalogue';
import { customFieldItems } from '../records/CustomFieldValue';
import type { CustomField } from '../records/CustomFieldInput';
import { FormDialog } from '../records/dialogs';
import { Composer } from '../timeline/Composer';
import { Timeline } from '../timeline/Timeline';
import { contactChanges, contactPath, type ContactKind, type Organisation, type Person } from './api';
import { ContactDeals } from './ContactDeals';
import { OrganisationFields, PersonFields } from './ContactFields';
import styles from './Contacts.module.css';
import {
  organisationDraft,
  organisationUpdateBody,
  personDraft,
  personUpdateBody,
  type OrganisationDraft,
  type PersonDraft,
} from './drafts';
import { useContactErrors } from './labels';
import { MergeDialog } from './Merge';
import { missingRequired, stillMissing, withMissingNo } from './missing';
import { Relationships } from './Relationships';
import { useDefaultCurrency } from './useDefaultCurrency';
import { useInvalid } from '../records/useInvalid';
import { LogTouchButton } from '../lists/LogTouch';
import { DraftsPanel } from '../outreach/Drafts';
import { OutreachPanel } from '../outreach/Eligibility';
import type { Eligibility } from '../outreach/api';

type Contact = Person | Organisation;

interface ContactPageProps {
  kind: ContactKind;
  record: Contact;
  me: Me;
  /** A sentence under the name (a person's title and organisation, an organisation's domain). */
  description?: string | undefined;
  /** The details of the kind of record, before the owner and the custom fields. */
  details: Description[];
  /** Who works where: the person's organisations or the organisation's people. */
  links: ReactNode;
  /** What the outreach rules allow each line the reader works in (absent for a deleted record). */
  outreach?: readonly Eligibility[] | undefined;
  /** The address the mail app opens a draft with (a person's first email). */
  email?: string | undefined;
}

export function ContactPage({
  kind,
  record,
  me,
  description,
  details,
  links,
  outreach,
  email,
}: ContactPageProps) {
  const { t } = useTranslation('shell');
  const { locale } = useLocale();
  const members = useMembers();
  const custom = useCustomFields(kind);
  const [editing, setEditing] = useState({ open: false, session: 0 });
  const [merging, setMerging] = useState({ open: false, session: 0 });
  const [deleting, setDeleting] = useState(false);
  const toast = useToast();
  const errors = useContactErrors();
  const deletePerson = useCommand('/v1/commands/person.delete', contactChanges);
  const deleteOrganisation = useCommand('/v1/commands/organisation.delete', contactChanges);
  const remove = kind === 'person' ? deletePerson : deleteOrganisation;
  const deleted = record.deletedAt !== undefined;
  const ns = kind === 'person' ? 'person' : 'organisation';
  const owner = members.data?.find((m) => m.userId === record.ownerId);
  // Required fields a record created by ingest or a form lacks (R-5.1.10): "Missing", not "Not set".
  const missing = missingRequired(custom.data ?? [], record.custom);
  const isMissing = (key: string) => missing.some((f) => f.key === key);
  const items: Description[] = [
    ...details,
    {
      key: 'country',
      term: t('contacts.form.country'),
      details: record.country === undefined ? t('common:records.empty') : countryName(locale, record.country),
    },
    {
      key: 'owner',
      term: t('contacts.form.owner'),
      details: owner === undefined ? t('common:records.owner.none') : displayName(owner),
    },
    ...customFieldItems(custom.data ?? [], record.custom).map((item) =>
      isMissing(item.key)
        ? { ...item, details: <Badge tone="warning">{t('contacts.page.fieldMissing')}</Badge> }
        : item,
    ),
  ];
  const subject = { type: kind, id: record.id };
  return (
    <>
      <PageHeader
        title={record.name}
        description={description}
        actions={
          deleted ? undefined : (
            <>
              <LogTouchButton target={{ kind, id: record.id, name: record.name }} />
              <Button
                onClick={() => {
                  setEditing((e) => ({ open: true, session: e.session + 1 }));
                }}
              >
                {t('contacts.page.edit')}
              </Button>
              <Menu
                align="end"
                trigger={
                  <IconButton
                    label={t('contacts.page.more')}
                    icon={<Icon.Ellipsis size={16} />}
                    variant="secondary"
                  />
                }
              >
                <MenuItem
                  onSelect={() => {
                    setMerging((m) => ({ open: true, session: m.session + 1 }));
                  }}
                >
                  {t('contacts.page.merge')}
                </MenuItem>
                <MenuItem
                  tone="danger"
                  onSelect={() => {
                    setDeleting(true);
                  }}
                >
                  {t('contacts.page.delete')}
                </MenuItem>
              </Menu>
            </>
          )
        }
      />
      {deleted ? <DeletedBanner kind={kind} record={record} /> : null}
      <div className={styles['page']}>
        <div className={styles['side']}>
          <Card className={styles['panel']}>
            <h2 className={styles['panelTitle']}>{t('contacts.page.details')}</h2>
            <DescriptionList layout="stacked" items={items} />
          </Card>
          <Card>{links}</Card>
          <Relationships
            kind={kind}
            recordId={record.id}
            relationships={record.relationships}
            me={me}
            readOnly={deleted}
          />
          <OutreachPanel outreach={deleted ? undefined : outreach} />
          <Card>
            <ContactDeals kind={kind} id={record.id} />
          </Card>
        </div>
        <div className={styles['main']}>
          <DraftsPanel
            filter={kind === 'person' ? { person: record.id } : { organisation: record.id }}
            to={email}
            readOnly={deleted}
          />
          {deleted ? null : <Composer subject={subject} me={me} />}
          <Timeline subject={subject} me={me} readOnly={deleted} />
        </div>
      </div>
      {editing.session === 0 ? null : (
        <EditContact
          key={editing.session}
          kind={kind}
          record={record}
          missing={missing}
          open={editing.open}
          onOpenChange={(open) => {
            setEditing((e) => ({ ...e, open }));
          }}
        />
      )}
      {merging.session === 0 ? null : (
        <MergeDialog
          key={merging.session}
          kind={kind}
          record={record}
          open={merging.open}
          onOpenChange={(open) => {
            setMerging((m) => ({ ...m, open }));
          }}
        />
      )}
      <Confirm
        open={deleting}
        onOpenChange={(next) => {
          setDeleting(next);
          if (!next) remove.reset();
        }}
        title={t(`contacts.page.${ns}DeleteTitle`, { name: record.name })}
        description={t(`contacts.page.${ns}DeleteText`)}
        confirmLabel={t('contacts.page.delete')}
        onConfirm={() =>
          (kind === 'person'
            ? deletePerson.mutateAsync({ body: { personId: record.id }, version: record.version })
            : deleteOrganisation.mutateAsync({ body: { organisationId: record.id }, version: record.version })
          ).then(() => {
            toast.success(t('contacts.page.deleted', { name: record.name }));
          })
        }
      >
        {remove.error === null ? null : <ErrorMessage error={remove.error} messages={errors} />}
      </Confirm>
    </>
  );
}

/** A deleted record: when it was deleted, and Restore; a merged one names the record it became. */
function DeletedBanner({ kind, record }: { kind: ContactKind; record: Contact }) {
  const { t } = useTranslation('shell');
  const { locale } = useLocale();
  const toast = useToast();
  const errors = useContactErrors();
  const restorePerson = useCommand('/v1/commands/person.restore', contactChanges);
  const restoreOrganisation = useCommand('/v1/commands/organisation.restore', contactChanges);
  const restore = kind === 'person' ? restorePerson : restoreOrganisation;
  const when = formatDate(locale, record.deletedAt ?? record.createdAt);
  const done = {
    onSuccess: () => {
      toast.success(t('contacts.page.restored', { name: record.name }));
    },
  };
  return (
    <div className={styles['banner']} role="status">
      {record.mergedInto === undefined ? (
        <>
          <span>{t('contacts.page.deletedOn', { date: when })}</span>
          <Button
            variant="primary"
            loading={restore.isPending}
            onClick={() => {
              if (kind === 'person')
                restorePerson.mutate({ body: { personId: record.id }, version: record.version }, done);
              else
                restoreOrganisation.mutate(
                  { body: { organisationId: record.id }, version: record.version },
                  done,
                );
            }}
          >
            {t('contacts.page.restore')}
          </Button>
        </>
      ) : (
        <span>
          {t('contacts.page.mergedInto', { date: when })}{' '}
          <Link to={contactPath(kind, record.mergedInto)} className={styles['link']}>
            {t('contacts.page.openMerged')}
          </Link>
        </span>
      )}
      {restore.error === null ? null : <ErrorMessage error={restore.error} messages={errors} />}
    </div>
  );
}

/**
 * The editor of a person's or an organisation's fields: sends only what changed, with the version. A
 * record missing required fields says which, above the form, and is not saved until they hold values
 * (R-5.1.10, inbound#a152): each one left empty says so. A missing yes/no field shows "no" and is
 * saved as no.
 */
function EditContact({
  kind,
  record,
  missing,
  open,
  onOpenChange,
}: {
  kind: ContactKind;
  record: Contact;
  /** The required custom fields the record has no value for. */
  missing: readonly CustomField[];
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const { t } = useTranslation('shell');
  const { locale } = useLocale();
  const errors = useContactErrors();
  const toast = useToast();
  const currency = useDefaultCurrency();
  const invalid = useInvalid();
  // The required fields the form was last sent without; each says so while it is empty.
  const [unfilled, setUnfilled] = useState<ReadonlySet<string>>(new Set());
  const updatePerson = useCommand('/v1/commands/person.update', contactChanges);
  const updateOrganisation = useCommand('/v1/commands/organisation.update', contactChanges);
  const update = kind === 'person' ? updatePerson : updateOrganisation;
  const isPerson = (c: Contact): c is Person => 'emails' in c;
  const [person, setPerson] = useState<PersonDraft | null>(() =>
    isPerson(record) ? personDraft(record) : null,
  );
  const [organisation, setOrganisation] = useState<OrganisationDraft | null>(() =>
    isPerson(record) ? null : organisationDraft(record),
  );
  const done = {
    onSuccess: () => {
      toast.success(t('contacts.page.saved'));
      onOpenChange(false);
    },
  };
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      size="lg"
      title={t('contacts.page.editTitle', { name: record.name })}
      description={
        missing.length === 0
          ? undefined
          : t('contacts.page.fillMissing', {
              count: missing.length,
              fields: formatList(
                locale,
                missing.map((f) => f.label),
              ),
            })
      }
      submitLabel={t('common:save')}
      busy={update.isPending}
      error={update.error}
      errors={errors}
      onSubmit={() => {
        if (invalid.any) return;
        const draft = person ?? organisation;
        if (draft === null) return;
        const left = stillMissing(missing, draft.custom);
        setUnfilled(new Set(left.map((f) => f.key)));
        if (left.length > 0) return;
        const custom = withMissingNo(missing, draft.custom);
        if (person !== null && isPerson(record)) {
          const body = personUpdateBody(record, { ...person, custom });
          if (body === null) onOpenChange(false);
          else updatePerson.mutate({ body, version: record.version }, done);
        } else if (organisation !== null && !isPerson(record)) {
          const body = organisationUpdateBody(record, { ...organisation, custom });
          if (body === null) onOpenChange(false);
          else updateOrganisation.mutate({ body, version: record.version }, done);
        }
      }}
    >
      {person !== null ? (
        <PersonFields
          draft={person}
          onChange={setPerson}
          onValidity={invalid.set}
          currency={currency}
          missing={unfilled}
        />
      ) : organisation !== null ? (
        <OrganisationFields
          draft={organisation}
          onChange={setOrganisation}
          onValidity={invalid.set}
          currency={currency}
          missing={unfilled}
        />
      ) : null}
    </FormDialog>
  );
}
