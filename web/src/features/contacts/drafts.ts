// A person's or an organisation's fields as a form holds them, and the command inputs made from them:
// a create sends what was filled in; an update sends only what changed, so the event's `changes` say
// what the person changed and nothing else (docs/SPEC.md R-3.3.1, R-3.3.3).
import type { BodyOf, Schemas } from '../../api/client';
import { NIL_ID, type Organisation, type OrganisationSize, type Person } from './api';

export type Phone = Schemas['Phone'];

export interface PersonDraft {
  name: string;
  title: string;
  emails: string[];
  phones: Phone[];
  country: string;
  ownerId: string | null;
  custom: Record<string, unknown>;
}

export interface OrganisationDraft {
  name: string;
  domains: string[];
  street: string;
  postalCode: string;
  city: string;
  region: string;
  country: string;
  size: OrganisationSize | '';
  industry: string;
  ownerId: string | null;
  custom: Record<string, unknown>;
}

/** The rows of a list with something typed in them, trimmed. */
export const filled = (rows: readonly string[]): string[] =>
  rows.map((r) => r.trim()).filter((r) => r !== '');

const filledPhones = (rows: readonly Phone[]): Phone[] =>
  rows
    .map((p) => ({ number: p.number.trim(), ...(p.label?.trim() ? { label: p.label.trim() } : {}) }))
    .filter((p) => p.number !== '');

/** A new person's form: nothing filled in, owned by whoever creates them. */
export function emptyPerson(ownerId: string | null): PersonDraft {
  return { name: '', title: '', emails: [''], phones: [{ number: '' }], country: '', ownerId, custom: {} };
}

export function emptyOrganisation(ownerId: string | null): OrganisationDraft {
  return {
    name: '',
    domains: [''],
    street: '',
    postalCode: '',
    city: '',
    region: '',
    country: '',
    size: '',
    industry: '',
    ownerId,
    custom: {},
  };
}

/** A person's form, filled in with their fields. */
export function personDraft(p: Person): PersonDraft {
  return {
    name: p.name,
    title: p.title ?? '',
    emails: p.emails.length === 0 ? [''] : [...p.emails],
    phones: p.phones.length === 0 ? [{ number: '' }] : p.phones.map((x) => ({ ...x })),
    country: p.country ?? '',
    ownerId: p.ownerId ?? null,
    custom: { ...p.custom },
  };
}

export function organisationDraft(o: Organisation): OrganisationDraft {
  return {
    name: o.name,
    domains: o.domains.length === 0 ? [''] : [...o.domains],
    street: o.street ?? '',
    postalCode: o.postalCode ?? '',
    city: o.city ?? '',
    region: o.region ?? '',
    country: o.country ?? '',
    size: o.size ?? '',
    industry: o.industry ?? '',
    ownerId: o.ownerId ?? null,
    custom: { ...o.custom },
  };
}

/** The custom values given: blank ones left out (a create has nothing to clear). */
function givenCustom(custom: Record<string, unknown>): Record<string, unknown> {
  return Object.fromEntries(Object.entries(custom).filter(([, v]) => v !== null && v !== undefined));
}

/** The custom values that differ from the record's, a cleared one as null (R-3.3.1). */
export function changedCustom(
  before: Readonly<Record<string, unknown>>,
  after: Readonly<Record<string, unknown>>,
): Record<string, unknown> {
  const out: Record<string, unknown> = {};
  for (const [key, value] of Object.entries(after)) {
    const was = before[key] ?? null;
    const now = value ?? null;
    if (JSON.stringify(was) !== JSON.stringify(now)) out[key] = now;
  }
  return out;
}

const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);

/** person.create's input from a new person's form, with the organisation they work for if chosen. */
export function personCreateBody(
  d: PersonDraft,
  organisationId: string | null,
): BodyOf<'/v1/commands/person.create'> {
  const emails = filled(d.emails);
  const phones = filledPhones(d.phones);
  const custom = givenCustom(d.custom);
  return {
    name: d.name.trim(),
    ...(d.title.trim() !== '' && { title: d.title.trim() }),
    ...(emails.length > 0 && { emails }),
    ...(phones.length > 0 && { phones }),
    ...(d.country !== '' && { country: d.country }),
    ...(d.ownerId !== null && { ownerId: d.ownerId }),
    ...(organisationId !== null && { organisationId }),
    ...(Object.keys(custom).length > 0 && { custom }),
  };
}

/** person.update's input: the fields that changed, or null when none did (nothing is sent). */
export function personUpdateBody(p: Person, d: PersonDraft): BodyOf<'/v1/commands/person.update'> | null {
  const before = personDraft(p);
  const emails = filled(d.emails);
  const phones = filledPhones(d.phones);
  const custom = changedCustom(p.custom, d.custom);
  const body: BodyOf<'/v1/commands/person.update'> = {
    personId: p.id,
    ...(d.name.trim() !== p.name.trim() && { name: d.name.trim() }),
    ...(d.title.trim() !== before.title.trim() && { title: d.title.trim() }),
    ...(!same(emails, p.emails) && { emails }),
    ...(!same(phones, filledPhones(p.phones)) && { phones }),
    ...(d.country !== before.country && { country: d.country }),
    ...(d.ownerId !== before.ownerId && { ownerId: d.ownerId ?? NIL_ID }),
    ...(Object.keys(custom).length > 0 && { custom }),
  };
  return Object.keys(body).length > 1 ? body : null;
}

/** organisation.create's input from a new organisation's form. */
export function organisationCreateBody(d: OrganisationDraft): BodyOf<'/v1/commands/organisation.create'> {
  const domains = filled(d.domains);
  const custom = givenCustom(d.custom);
  const text = (key: 'street' | 'postalCode' | 'city' | 'region' | 'industry') =>
    d[key].trim() === '' ? {} : { [key]: d[key].trim() };
  return {
    name: d.name.trim(),
    ...(domains.length > 0 && { domains }),
    ...text('street'),
    ...text('postalCode'),
    ...text('city'),
    ...text('region'),
    ...text('industry'),
    ...(d.country !== '' && { country: d.country }),
    ...(d.size !== '' && { size: d.size }),
    ...(d.ownerId !== null && { ownerId: d.ownerId }),
    ...(Object.keys(custom).length > 0 && { custom }),
  };
}

/** organisation.update's input: the fields that changed, or null when none did. */
export function organisationUpdateBody(
  o: Organisation,
  d: OrganisationDraft,
): BodyOf<'/v1/commands/organisation.update'> | null {
  const before = organisationDraft(o);
  const domains = filled(d.domains);
  const custom = changedCustom(o.custom, d.custom);
  const text = (key: 'name' | 'street' | 'postalCode' | 'city' | 'region' | 'industry') =>
    d[key].trim() === before[key].trim() ? {} : { [key]: d[key].trim() };
  const body: BodyOf<'/v1/commands/organisation.update'> = {
    organisationId: o.id,
    ...text('name'),
    ...text('street'),
    ...text('postalCode'),
    ...text('city'),
    ...text('region'),
    ...text('industry'),
    ...(!same(domains, o.domains) && { domains }),
    ...(d.country !== before.country && { country: d.country }),
    ...(d.size !== before.size && { size: d.size }),
    ...(d.ownerId !== before.ownerId && { ownerId: d.ownerId ?? NIL_ID }),
    ...(Object.keys(custom).length > 0 && { custom }),
  };
  return Object.keys(body).length > 1 ? body : null;
}
