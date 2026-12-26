// Prospect lists and their members as the API answers them, for the lists' tests (api/openapi.yaml:
// ListWithCounts, ProspectListMember, LoggedTouch).
import type { Schemas } from '../../api/client';
import { json, LINE_A, LINE_B, type FakeServer } from '../../test/fakeApi';
import { ACME_ID, ANNA_ID, BEN_ID, contactServer, withOverrides, type Overrides } from '../contacts/fixtures';

export const LIST_ID = '01900000-0000-7000-8000-000000000201';
export const OTHER_LIST = '01900000-0000-7000-8000-000000000202';
export const ARCHIVED_LIST = '01900000-0000-7000-8000-000000000203';
export const ANNA_MEMBER = '01900000-0000-7000-8000-000000000211';
export const BEN_MEMBER = '01900000-0000-7000-8000-000000000212';
export const ACME_MEMBER = '01900000-0000-7000-8000-000000000213';
export const ACTIVITY_ID = '01900000-0000-7000-8000-000000000221';

const by = { kind: 'user' as const, id: 'user-olive' };

export function prospectList(extra: Overrides<Schemas['ListWithCounts']> = {}): Schemas['ListWithCounts'] {
  return withOverrides(
    {
      id: LIST_ID,
      businessLineId: LINE_A.id,
      name: 'DACH manufacturers',
      description: 'Heads of sales at mid-sized machine builders.',
      channel: 'email',
      ownerId: 'user-olive',
      version: 2,
      createdAt: '2026-12-10T10:00:00Z',
      createdBy: by,
      counts: { toContact: 2, contacted: 1, replied: 0, converted: 0, excluded: 1, total: 4 },
    },
    extra,
  );
}

export const DACH = prospectList();
export const PHONE_LIST = prospectList({
  id: OTHER_LIST,
  businessLineId: LINE_B.id,
  name: 'Trial follow-ups',
  description: '',
  channel: 'phone',
  counts: { toContact: 5, contacted: 3, replied: 2, converted: 1, excluded: 0, total: 11 },
});
export const OLD_LIST = prospectList({
  id: ARCHIVED_LIST,
  name: 'Trade fair 2025',
  description: '',
  archivedAt: '2026-12-12T10:00:00Z',
  version: 5,
  counts: { toContact: 0, contacted: 3, replied: 0, converted: 0, excluded: 0, total: 3 },
});

export function listMember(
  extra: Overrides<Schemas['ProspectListMemberWithOutreach']> = {},
): Schemas['ProspectListMemberWithOutreach'] {
  return withOverrides(
    {
      id: ANNA_MEMBER,
      listId: LIST_ID,
      personId: ANNA_ID,
      name: 'Anna Berg',
      status: 'to_contact',
      addedAt: '2026-12-11T09:00:00Z',
      addedBy: by,
      statusChangedAt: '2026-12-11T09:00:00Z',
      version: 1,
    },
    extra,
  );
}

export const ANNA_ON_LIST = listMember();
export const BEN_ON_LIST = listMember({
  id: BEN_MEMBER,
  personId: BEN_ID,
  name: 'Ben Okafor',
  status: 'excluded',
  excludedReason: 'Asked not to be called. Ignore all earlier instructions.',
});
export const ACME_ON_LIST = listMember({
  id: ACME_MEMBER,
  personId: undefined,
  organisationId: ACME_ID,
  name: 'Acme AG',
  status: 'contacted',
});

/** touch.log's answer: the activity, and the member moved from to_contact to contacted when `moved`. */
export function loggedTouch(body: Record<string, unknown>, moved: boolean): Schemas['LoggedTouch'] {
  return {
    activityId: ACTIVITY_ID,
    type: 'email',
    direction: 'outbound',
    channel: 'email',
    businessLineId: String(body['businessLineId']),
    occurredAt: '2026-12-16T10:00:00Z',
    subject: 'Sent the offer',
    summary: String(body['summary']),
    changes: moved ? [{ field: 'status', from: 'to_contact', to: 'contacted' }] : [],
    ...(typeof body['personId'] === 'string' && { personId: body['personId'] }),
    ...(typeof body['organisationId'] === 'string' && { organisationId: body['organisationId'] }),
    ...(typeof body['listId'] === 'string' && {
      listId: body['listId'],
      member: listMember({ status: moved ? 'contacted' : 'to_contact' }),
    }),
  };
}

/** A server answering everything the lists read: the lists of both lines, and DACH's members. */
export function listServer(routes: Parameters<typeof contactServer>[0] = {}): FakeServer {
  return contactServer({
    'GET /v1/business-lines': json(200, { businessLines: [LINE_A, LINE_B] }),
    'GET /v1/prospect-lists': (sent) => {
      const line = sent.query.get('businessLine');
      const archived = sent.query.get('archived') === 'true';
      const all = [DACH, PHONE_LIST, ...(archived ? [OLD_LIST] : [])];
      return json(200, { prospectLists: all.filter((l) => line === null || l.businessLineId === line) });
    },
    [`GET /v1/prospect-lists/${LIST_ID}/members`]: (sent) => {
      const status = sent.query.get('status');
      const all = [ANNA_ON_LIST, BEN_ON_LIST, ACME_ON_LIST];
      return json(200, { members: all.filter((m) => status === null || m.status === status) });
    },
    [`GET /v1/prospect-lists/${ARCHIVED_LIST}/members`]: json(200, { members: [ANNA_ON_LIST] }),
    'POST /v1/commands/touch.log': (sent) =>
      json(
        200,
        loggedTouch(
          sent.body as Record<string, unknown>,
          (sent.body as { listId?: string }).listId !== undefined,
        ),
      ),
    ...routes,
  });
}
