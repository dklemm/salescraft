// A new person or organisation (docs/SPEC.md R-3.3.1 to R-3.3.3, R-5.1.10): the form in a dialog, with
// the duplicate hint: an email address or a domain the CRM has already says so with a link while it is
// typed, and a create the server answers with an existing record (`created: false`) shows that one.
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useCommand } from '../../api/catalogue';
import { ApiError, type Me } from '../../api/client';
import { Link, useRouter } from '../../app/router';
import { useToast } from '../../ui/overlay';
import { RecordPicker } from '../records/RecordPicker';
import { useDebounced } from '../records/useDebounced';
import { FormDialog } from '../records/dialogs';
import {
  contactChanges,
  contactPath,
  useDomainHolder,
  useEmailHolder,
  type ContactKind,
  type Organisation,
  type Person,
} from './api';
import { OrganisationFields, PersonFields } from './ContactFields';
import styles from './Contacts.module.css';
import {
  emptyOrganisation,
  emptyPerson,
  filled,
  organisationCreateBody,
  personCreateBody,
  type OrganisationDraft,
  type PersonDraft,
} from './drafts';
import { useContactErrors } from './labels';
import { useInvalid } from '../records/useInvalid';

/** How long typing pauses before the duplicate hint looks the address up. */
export const HINT_DEBOUNCE_MS = 300;

interface NewContactProps {
  kind: ContactKind;
  me: Me;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** The currency a new custom money value takes. */
  currency: string;
}

/** "Already in the CRM": the record that has the address or domain, linked, said politely. */
function Existing({ kind, record }: { kind: ContactKind; record: Person | Organisation }) {
  const { t } = useTranslation('shell');
  return (
    <p role="status" className={styles['hint']}>
      {record.deletedAt === undefined
        ? t('contacts.new.exists')
        : t(
            kind === 'person' ? 'contacts.new.existsDeletedPerson' : 'contacts.new.existsDeletedOrganisation',
          )}{' '}
      <Link to={contactPath(kind, record.id)} className={styles['link']}>
        {record.name}
      </Link>
    </p>
  );
}

/** The dialog that creates a person or an organisation; on success it opens the new record's page. */
export function NewContact({ kind, me, open, onOpenChange, currency }: NewContactProps) {
  const { t } = useTranslation('shell');
  const errors = useContactErrors();
  const toast = useToast();
  const { navigate } = useRouter();
  const createPerson = useCommand('/v1/commands/person.create', contactChanges);
  const createOrganisation = useCommand('/v1/commands/organisation.create', contactChanges);
  const create = kind === 'person' ? createPerson : createOrganisation;
  const [person, setPerson] = useState<PersonDraft>(() => emptyPerson(me.user.id));
  const [organisation, setOrganisation] = useState<OrganisationDraft>(() => emptyOrganisation(me.user.id));
  const [worksFor, setWorksFor] = useState<string | null>(null);
  const [found, setFound] = useState<Person | Organisation | null>(null);
  const invalid = useInvalid();
  const first =
    kind === 'person' ? (filled(person.emails)[0] ?? '') : (filled(organisation.domains)[0] ?? '');
  const term = useDebounced(first, HINT_DEBOUNCE_MS);
  const emailHolder = useEmailHolder(kind === 'person' ? term : '');
  const domainHolder = useDomainHolder(kind === 'organisation' ? term : '');
  const holder = (kind === 'person' ? emailHolder.data : domainHolder.data) ?? null;
  const shown = found ?? holder;
  // A deleted holder is the server's 409 person_deleted / organisation_deleted: the hint says it with
  // a link to the record, whose page restores it.
  const deletedRefusal =
    create.error instanceof ApiError &&
    (create.error.code === 'person_deleted' || create.error.code === 'organisation_deleted');
  const done = (record: Person | Organisation, created: boolean) => {
    if (!created) {
      setFound(record);
      return;
    }
    toast.success(
      t(kind === 'person' ? 'contacts.new.createdPerson' : 'contacts.new.createdOrganisation', {
        name: record.name,
      }),
    );
    onOpenChange(false);
    navigate(contactPath(kind, record.id));
  };
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      title={t(kind === 'person' ? 'contacts.new.personTitle' : 'contacts.new.organisationTitle')}
      submitLabel={t(kind === 'person' ? 'contacts.new.createPerson' : 'contacts.new.createOrganisation')}
      busy={create.isPending}
      error={deletedRefusal && shown !== null ? null : create.error}
      errors={errors}
      size="lg"
      onSubmit={() => {
        if (invalid.any) return;
        setFound(null);
        if (kind === 'person') {
          createPerson.mutate(
            { body: personCreateBody(person, worksFor) },
            {
              onSuccess: (p) => {
                done(p, p.created);
              },
            },
          );
        } else {
          createOrganisation.mutate(
            { body: organisationCreateBody(organisation) },
            {
              onSuccess: (o) => {
                done(o, o.created);
              },
            },
          );
        }
      }}
    >
      {kind === 'person' ? (
        <>
          <PersonFields draft={person} onChange={setPerson} onValidity={invalid.set} currency={currency} />
          <RecordPicker
            kind="organisation"
            label={t('contacts.form.worksFor')}
            value={worksFor}
            onChange={setWorksFor}
          />
        </>
      ) : (
        <OrganisationFields
          draft={organisation}
          onChange={setOrganisation}
          onValidity={invalid.set}
          currency={currency}
        />
      )}
      {shown === null ? null : <Existing kind={kind} record={shown} />}
    </FormDialog>
  );
}
