// Who works where (docs/SPEC.md R-3.3.7, R-5.1.10): a person's organisations, the main one marked, and
// an organisation's people; links are added with a job title, made the main one, or removed, each a
// person.link_organisation or person.unlink_organisation.
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useCommand } from '../../api/catalogue';
import type { Schemas } from '../../api/client';
import { Link } from '../../app/router';
import { Badge, Button, Checkbox, FormField, TextInput } from '../../ui/base';
import { ErrorMessage } from '../../ui/messages';
import { useToast } from '../../ui/overlay';
import { RecordPicker } from '../records/RecordPicker';
import { FormDialog, RowMenu, useDialog } from '../records/dialogs';
import { contactChanges, contactPath, type ContactKind } from './api';
import styles from './Contacts.module.css';
import { useContactErrors } from './labels';

/** One link as the panel lists it, from either side. */
interface LinkRow {
  personId: string;
  organisationId: string;
  /** The other side's name: the organisation's on a person's page, the person's on an organisation's. */
  name: string;
  jobTitle?: string | undefined;
  primary: boolean;
  /** On an organisation's page, the person's version: a link changes the person (If-Match). */
  personVersion?: number | undefined;
}

interface LinksProps {
  kind: ContactKind;
  recordId: string;
  /**
   * The person's version on a person's page: links change it (If-Match). On an organisation's page each
   * row carries its person's; a person picked to link there was not read, so none is sent for them.
   */
  version?: number | undefined;
  rows: readonly LinkRow[];
  /** An organisation's people may be more than the rows shown (the first 100). */
  total?: number | undefined;
  readOnly: boolean;
}

/**
 * The refusals of the link commands: a person or organisation deleted meantime is no address or domain
 * taken (as on create), but a record gone from under the link.
 */
function useLinkErrors() {
  const { t } = useTranslation('shell');
  return {
    ...useContactErrors(),
    person_deleted: t('contacts.errors.linkDeleted'),
    organisation_deleted: t('contacts.errors.linkDeleted'),
  };
}

/** A person's organisations as link rows. */
export const organisationRows = (
  personId: string,
  orgs: readonly Schemas['PersonOrganisation'][],
): LinkRow[] =>
  orgs.map((o) => ({
    personId,
    organisationId: o.organisationId,
    name: o.name,
    jobTitle: o.jobTitle,
    primary: o.primary,
  }));

/** An organisation's people as link rows. */
export const peopleRows = (
  organisationId: string,
  people: readonly Schemas['OrganisationPerson'][],
): LinkRow[] =>
  people.map((p) => ({
    personId: p.personId,
    organisationId,
    name: p.name,
    jobTitle: p.jobTitle,
    primary: p.primary,
    personVersion: p.version,
  }));

export function Links({ kind, recordId, version, rows, total, readOnly }: LinksProps) {
  const { t } = useTranslation('shell');
  const errors = useLinkErrors();
  const toast = useToast();
  const adding = useDialog<null>();
  const link = useCommand('/v1/commands/person.link_organisation', contactChanges);
  const unlink = useCommand('/v1/commands/person.unlink_organisation', contactChanges);
  const other: ContactKind = kind === 'person' ? 'organisation' : 'person';
  const ns = kind === 'person' ? 'organisations' : 'people';
  const otherId = (r: LinkRow) => (other === 'person' ? r.personId : r.organisationId);
  const error = link.error ?? unlink.error;
  /** The version of the person a row links, as read (R-5.1.10). */
  const versionOf = (r: LinkRow) => (kind === 'person' ? version : r.personVersion);
  return (
    <section aria-labelledby="contact-links" className={styles['panel']}>
      <div className={styles['panelHead']}>
        <h2 id="contact-links" className={styles['panelTitle']}>
          {t(`contacts.links.${ns}Title`)}
          {total !== undefined && total > rows.length ? ` (${String(total)})` : ''}
        </h2>
        {readOnly ? null : (
          <Button
            size="sm"
            onClick={() => {
              adding.show(null);
            }}
          >
            {t(`contacts.links.${ns}Add`)}
          </Button>
        )}
      </div>
      {rows.length === 0 ? <p className={styles['muted']}>{t(`contacts.links.${ns}None`)}</p> : null}
      <ul className={styles['list']}>
        {rows.map((r) => (
          <li key={otherId(r)} className={styles['item']}>
            <span className={styles['itemText']}>
              <span>
                <Link to={contactPath(other, otherId(r))} className={styles['link']}>
                  {r.name}
                </Link>{' '}
                {r.primary && kind === 'person' ? (
                  <Badge tone="accent">{t('contacts.links.main')}</Badge>
                ) : null}
              </span>
              {r.jobTitle === undefined || r.jobTitle === '' ? null : (
                <span className={styles['muted']}>{r.jobTitle}</span>
              )}
            </span>
            {readOnly ? null : (
              <RowMenu
                name={r.name}
                actions={[
                  ...(kind === 'person' && !r.primary
                    ? [
                        {
                          label: t('contacts.links.makeMain'),
                          onSelect: () => {
                            link.mutate({
                              body: { personId: r.personId, organisationId: r.organisationId, primary: true },
                              version: versionOf(r),
                            });
                          },
                        },
                      ]
                    : []),
                  {
                    label: t('contacts.links.remove'),
                    onSelect: () => {
                      unlink.mutate(
                        {
                          body: { personId: r.personId, organisationId: r.organisationId },
                          version: versionOf(r),
                        },
                        {
                          onSuccess: () => {
                            toast.success(t('contacts.links.removed', { name: r.name }));
                          },
                        },
                      );
                    },
                  },
                ]}
              />
            )}
          </li>
        ))}
      </ul>
      {error === null ? null : <ErrorMessage error={error} messages={errors} />}
      <AddLink
        key={adding.session}
        kind={kind}
        recordId={recordId}
        version={version}
        open={adding.open}
        onOpenChange={adding.setOpen}
      />
    </section>
  );
}

function AddLink({
  kind,
  recordId,
  version,
  open,
  onOpenChange,
}: {
  kind: ContactKind;
  recordId: string;
  version: number | undefined;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const { t } = useTranslation('shell');
  const errors = useLinkErrors();
  const toast = useToast();
  const link = useCommand('/v1/commands/person.link_organisation', contactChanges);
  const [other, setOther] = useState<string | null>(null);
  const [jobTitle, setJobTitle] = useState('');
  const [primary, setPrimary] = useState(false);
  const ns = kind === 'person' ? 'organisations' : 'people';
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      title={t(`contacts.links.${ns}AddTitle`)}
      submitLabel={t('contacts.links.submit')}
      busy={link.isPending}
      error={link.error}
      errors={errors}
      onSubmit={() => {
        if (other === null) return;
        const ids =
          kind === 'person'
            ? { personId: recordId, organisationId: other }
            : { personId: other, organisationId: recordId };
        link.mutate(
          {
            body: {
              ...ids,
              ...(jobTitle.trim() !== '' && { jobTitle: jobTitle.trim() }),
              ...(primary && { primary: true }),
            },
            version,
          },
          {
            onSuccess: () => {
              toast.success(t('contacts.links.added'));
              onOpenChange(false);
            },
          },
        );
      }}
    >
      <RecordPicker
        kind={kind === 'person' ? 'organisation' : 'person'}
        label={t(`contacts.links.${ns}Pick`)}
        value={other}
        onChange={setOther}
        required
      />
      <FormField label={t('contacts.links.jobTitle')}>
        <TextInput
          maxLength={200}
          value={jobTitle}
          onChange={(e) => {
            setJobTitle(e.target.value);
          }}
        />
      </FormField>
      <Checkbox
        label={t('contacts.links.primary')}
        checked={primary}
        onCheckedChange={(next) => {
          setPrimary(next === true);
        }}
      />
    </FormDialog>
  );
}
