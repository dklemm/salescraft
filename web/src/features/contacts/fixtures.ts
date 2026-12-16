// Records as the API answers them, for the contact and timeline screens' tests (api/openapi.yaml).
import type { Schemas } from '../../api/client';
import { fakeServer, json, LINE_A, LINE_B, member, type FakeServer } from '../../test/fakeApi';

export const ANNA_ID = '01900000-0000-7000-8000-0000000000a1';
export const BEN_ID = '01900000-0000-7000-8000-0000000000a2';
export const ACME_ID = '01900000-0000-7000-8000-0000000000b1';
export const GLOBEX_ID = '01900000-0000-7000-8000-0000000000b2';
export const REL_ID = '01900000-0000-7000-8000-0000000000c1';
export const DEAL_ID = '01900000-0000-7000-8000-0000000000d1';

const by = { kind: 'user' as const, id: 'user-olive' };

/** The value, failing the test where it is missing. */
export function present<T>(value: T | null | undefined): T {
  if (value === null || value === undefined) throw new Error('expected a value, found none');
  return value;
}

/** Overrides for a fixture: a field set to undefined is left out of the record. */
export type Overrides<T> = { [K in keyof T]?: T[K] | undefined };

/** The record with the overrides applied, fields overridden with undefined removed. */
export function withOverrides<T extends object>(base: T, extra: Overrides<T>): T {
  const merged = Object.entries({ ...base, ...extra }).filter(([, value]) => value !== undefined);
  return Object.fromEntries(merged) as T;
}

export function relationship(extra: Overrides<Schemas['Relationship']> = {}): Schemas['Relationship'] {
  return withOverrides(
    {
      id: REL_ID,
      businessLineId: LINE_A.id,
      personId: ANNA_ID,
      status: 'customer',
      contactBasis: 'existing_customer',
      ownerId: 'user-olive',
      tags: ['vip'],
      custom: {},
      version: 4,
      createdAt: '2026-12-01T10:00:00Z',
      createdBy: by,
    },
    extra,
  );
}

export function person(extra: Overrides<Schemas['Person']> = {}): Schemas['Person'] {
  return withOverrides(
    {
      id: ANNA_ID,
      name: 'Anna Berg',
      title: 'Head of sales',
      emails: ['anna@acme.example'],
      phones: [{ number: '+41 44 000 00 00', label: 'work' }],
      country: 'CH',
      ownerId: 'user-olive',
      organisations: [{ organisationId: ACME_ID, name: 'Acme AG', primary: true, jobTitle: 'CSO' }],
      relationships: [relationship()],
      custom: {},
      version: 7,
      createdAt: '2026-12-01T10:00:00Z',
      createdBy: by,
    },
    extra,
  );
}

export function organisation(
  extra: Overrides<Schemas['OrganisationDetail']> = {},
): Schemas['OrganisationDetail'] {
  return withOverrides(
    {
      id: ACME_ID,
      name: 'Acme AG',
      domains: ['acme.example'],
      street: 'Bahnhofstrasse 1',
      postalCode: '8001',
      city: 'Zürich',
      country: 'CH',
      size: '51-200',
      industry: 'Machinery',
      ownerId: 'user-olive',
      people: [{ personId: ANNA_ID, name: 'Anna Berg', primary: true, jobTitle: 'CSO', version: 4 }],
      peopleCount: 1,
      relationships: [relationship({ personId: undefined, organisationId: ACME_ID })],
      custom: {},
      version: 3,
      createdAt: '2026-12-01T10:00:00Z',
      createdBy: by,
    },
    extra,
  );
}

export function deal(extra: Overrides<Schemas['Deal']> = {}): Schemas['Deal'] {
  return withOverrides(
    {
      id: DEAL_ID,
      title: 'Pilot project',
      businessLineId: LINE_A.id,
      pipelineId: '01900000-0000-7000-8000-0000000000e1',
      stageId: '01900000-0000-7000-8000-0000000000e2',
      status: 'open',
      currency: 'EUR',
      valueMinor: 1200000,
      weightedValueMinor: 600000,
      winProbability: 50,
      motionType: 'generic',
      motion: {},
      people: [],
      tags: [],
      custom: {},
      rank: 'm',
      rotting: false,
      rottingDays: 0,
      idleDays: 0,
      nextActivityMissing: true,
      valueIncomplete: [],
      stageEnteredAt: '2026-12-01T10:00:00Z',
      touchedAt: '2026-12-01T10:00:00Z',
      version: 1,
      createdAt: '2026-12-01T10:00:00Z',
      createdBy: by,
    },
    extra,
  );
}

export const MEMBERS = [member('Olive', 'owner', undefined, 'user-olive'), member('Max', 'member')];

/** A server answering everything a contact page reads, with an empty timeline. */
export function contactServer(routes: Parameters<typeof fakeServer>[0] = {}): FakeServer {
  return fakeServer({
    'GET /v1/business-lines': json(200, { businessLines: [LINE_A, LINE_B] }),
    'GET /v1/members': json(200, { members: MEMBERS }),
    'GET /v1/custom-fields': json(200, { customFields: [] }),
    'GET /v1/currencies': json(200, { currencies: [{ code: 'EUR', exponent: 2 }] }),
    'GET /v1/activity-types': json(200, { activityTypes: [{ key: 'call', builtIn: true }] }),
    'GET /v1/pipelines': json(200, { pipelines: [] }),
    'GET /v1/deals': json(200, { deals: [] }),
    'GET /v1/timeline': json(200, { planned: [], pinned: [], items: [] }),
    'GET /v1/outreach/drafts': json(200, { drafts: [] }),
    ...routes,
  });
}
