// The outreach rules in the web app (docs/SPEC.md §3.14, R-5.1.25): the rules in force, the verified
// countries and the workspace's own rules as TanStack Query hooks over the generated client; outreach
// commands sent so that a refusal by the rules (403 outreach_denied) keeps what it denied, for the
// override; the agents' drafts; and the pure pieces the screens share (a mail link, the checks the server
// makes on an override's reason and a rule's key).
import {
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
  type QueryKey,
} from '@tanstack/react-query';

import { catalogueKeys, useCommand } from '../../api/catalogue';
import {
  ApiError,
  call,
  ifMatch,
  networkError,
  unwrap,
  type Api,
  type CommandCall,
  type CommandPath,
  type Schemas,
} from '../../api/client';
import { useApi } from '../../api/context';
import type { paths } from '../../api/generated/schema';
import { listKeys } from '../lists/api';
import { timelineKeys } from '../timeline/api';

export type Rule = Schemas['Rule'];
export type VerifiedCountry = Schemas['VerifiedCountry'];
export type Eligibility = Schemas['Eligibility'];
export type ChannelEligibility = Schemas['ChannelEligibility'];
export type Denial = Schemas['Denial'];
export type Draft = Schemas['OutreachDraft'];
export type Channel = ChannelEligibility['channel'];
export type Basis = Rule['bases'][number];

/** Where the rules are set (Settings › Outreach). */
export const OUTREACH_PATH = '/settings/outreach';

export const CHANNELS: readonly Channel[] = ['email', 'phone', 'linkedin', 'sms'];
export const BASES: readonly Basis[] = ['cold', 'inbound', 'consent', 'existing_customer', 'referral'];

/** The most characters an override's reason holds (R-3.14, `command.OutreachOverride`). */
export const OVERRIDE_MAX = 1000;
/** The most characters a verified country's note holds (R-3.14.6). */
export const NOTE_MAX = 1000;
/** The most characters a workspace rule's explanation holds (R-3.14.6). */
export const EXPLANATION_MAX = 500;
/** The most characters a workspace rule's key holds (R-3.14.6). */
export const KEY_MAX = 64;

export const outreachKeys = {
  root: ['outreach'] as const,
  rules: ['outreach', 'rules'] as const,
  verified: ['outreach', 'verified'] as const,
  drafts: (filter: DraftFilter) => ['outreach', 'drafts', filter] as const,
};

/**
 * What a change of the rules changes: the rules, and every eligibility the app shows (the people's and
 * organisations' pages, the lists' members).
 */
export const ruleChanges: readonly QueryKey[] = [
  outreachKeys.root,
  catalogueKeys.people,
  catalogueKeys.organisations,
  listKeys.root,
];

/**
 * What marking a draft sent changes: the drafts, the timelines (its touch), a list member's status,
 * Today and the activity types (as a logged touch does, R-3.11.4).
 */
export const draftChanges: readonly QueryKey[] = [
  outreachKeys.root,
  listKeys.root,
  timelineKeys.root,
  catalogueKeys.activityTypes,
  ['today'],
];

/** The rule set in force and its rules, the CRM's then the workspace's. */
export function useOutreachRules() {
  const api = useApi();
  return useQuery({
    queryKey: outreachKeys.rules,
    queryFn: () => call(api.GET('/v1/outreach/rules')),
  });
}

/** The countries an admin verified for cold outreach. */
export function useVerifiedCountries() {
  const api = useApi();
  return useQuery({
    queryKey: outreachKeys.verified,
    queryFn: async () => (await call(api.GET('/v1/outreach/verified-countries'))).countries,
  });
}

/** A command that changes the rules (verify, unverify, add or remove a rule). */
export function useRuleCommand<P extends CommandPath>(path: P) {
  return useCommand(path, ruleChanges);
}

/** Whose drafts to read: a person's, an organisation's or a list's. */
export type DraftFilter = { person: string } | { organisation: string } | { list: string };

/** The drafts still to send (status draft), newest first, a page at a time. */
export function useDrafts(filter: DraftFilter, enabled = true) {
  const api = useApi();
  return useInfiniteQuery({
    queryKey: outreachKeys.drafts(filter),
    enabled,
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) =>
      call(
        api.GET('/v1/outreach/drafts', {
          params: {
            query: {
              ...filter,
              status: 'draft',
              limit: 20,
              ...(pageParam !== undefined && { cursor: pageParam }),
            },
          },
        }),
      ),
    getNextPageParam: (page) => page.nextCursor,
  });
}

/**
 * A refusal by the outreach rules (403 outreach_denied, R-3.14.7): the rule that denied, every denying
 * rule, the server's reason (English, for logs, never shown), the channel, the country, the target it
 * names (a batch's first one denied, R-3.14.4) and whether a person may override it.
 */
export class OutreachDenied extends ApiError {
  readonly rule: string;
  readonly rules: readonly string[];
  readonly reason: string;
  readonly channel: Channel | undefined;
  readonly country: string | undefined;
  readonly personId: string | undefined;
  readonly organisationId: string | undefined;
  readonly overridable: boolean;

  constructor(fields: {
    status: number;
    traceId?: string | undefined;
    rule: string;
    rules: readonly string[];
    reason: string;
    channel?: Channel | undefined;
    country?: string | undefined;
    personId?: string | undefined;
    organisationId?: string | undefined;
    overridable: boolean;
  }) {
    super(fields.status, 'outreach_denied', fields.traceId);
    this.name = 'OutreachDenied';
    this.rule = fields.rule;
    this.rules = fields.rules;
    this.reason = fields.reason;
    this.channel = fields.channel;
    this.country = fields.country;
    this.personId = fields.personId;
    this.organisationId = fields.organisationId;
    this.overridable = fields.overridable;
  }
}

const isString = (v: unknown): v is string => typeof v === 'string';

/**
 * The refusal a problem body holds when it is the outreach rules' (code outreach_denied), else
 * undefined. Fields the body lacks or holds in another shape are left out, never guessed: a refusal
 * without `overridable: true` cannot be overridden.
 */
export function denialOf(status: number, body: unknown): OutreachDenied | undefined {
  if (typeof body !== 'object' || body === null) return undefined;
  const p = body as Record<string, unknown>;
  if (p['code'] !== 'outreach_denied') return undefined;
  const rules = Array.isArray(p['rules']) ? p['rules'].filter(isString) : [];
  const rule = isString(p['rule']) ? p['rule'] : (rules[0] ?? '');
  const channel = CHANNELS.find((c) => c === p['channel']);
  return new OutreachDenied({
    status,
    traceId: isString(p['traceId']) ? p['traceId'] : undefined,
    rule,
    rules: rules.length > 0 ? rules : rule === '' ? [] : [rule],
    reason: isString(p['reason']) ? p['reason'] : isString(p['detail']) ? p['detail'] : '',
    channel,
    country: isString(p['country']) ? p['country'] : undefined,
    personId: isString(p['personId']) ? p['personId'] : undefined,
    organisationId: isString(p['organisationId']) ? p['organisationId'] : undefined,
    overridable: p['overridable'] === true,
  });
}

type AnswerOf<P extends CommandPath> = paths[P]['post']['responses'][200]['content']['application/json'];

/** Sends an outreach command: its answer, a refusal by the rules as OutreachDenied, else an ApiError. */
export async function sendOutreach<P extends CommandPath>(
  api: Api,
  path: P,
  { body, version }: CommandCall<P>,
): Promise<AnswerOf<P>> {
  const init = { body, ...(version !== undefined && { params: { header: ifMatch(version) } }) };
  // As sendCommand (api/client.ts): openapi-fetch cannot narrow its overloads for a generic path.
  const post = api.POST as unknown as (
    path: string,
    init: object,
  ) => Promise<{ data?: AnswerOf<P>; error?: unknown; response: Response }>;
  let result: { data?: AnswerOf<P>; error?: unknown; response: Response };
  try {
    result = await post.call(api, path, init);
  } catch {
    throw networkError();
  }
  const denied = result.response.ok ? undefined : denialOf(result.response.status, result.error);
  if (denied !== undefined) throw denied;
  return unwrap(result);
}

/** An outreach command as a mutation, its refusal by the rules an OutreachDenied (as useCommand). */
export function useOutreachCommand<P extends CommandPath>(path: P, changes: readonly QueryKey[]) {
  const api = useApi();
  const client = useQueryClient();
  return useMutation({
    mutationFn: (input: CommandCall<P>) => sendOutreach(api, path, input),
    onSettled: () => Promise.all(changes.map((queryKey) => client.invalidateQueries({ queryKey }))),
  });
}

/** The refusal of the outreach rules in an error, if it is one. */
export function deniedBy(error: unknown): OutreachDenied | null {
  return error instanceof OutreachDenied ? error : null;
}

export type ReasonProblem = 'required' | 'tooLong';

/** Why the server would refuse an override's reason: blank, or over 1,000 characters (code points). */
export function overrideProblem(reason: string): ReasonProblem | undefined {
  if (reason.trim() === '') return 'required';
  if (Array.from(reason).length > OVERRIDE_MAX) return 'tooLong';
  return undefined;
}

/** Why the server would refuse a verified country's note: blank, or over 1,000 characters. */
export function noteProblem(note: string): ReasonProblem | undefined {
  const kept = note.trim();
  if (kept === '') return 'required';
  if (Array.from(kept).length > NOTE_MAX) return 'tooLong';
  return undefined;
}

/** Whether the server takes a workspace rule's key: 1–64 ASCII letters, digits and hyphens. */
export function validKey(key: string): boolean {
  return key.length >= 1 && key.length <= KEY_MAX && /^[A-Za-z0-9-]+$/.test(key);
}

/**
 * A `mailto:` link that opens the reader's mail app on a draft (RFC 6068): the address, if any, and
 * the subject and body, each percent-encoded as UTF-8, line breaks as CRLF.
 */
export function mailtoHref({
  to,
  subject,
  body,
}: {
  to?: string | undefined;
  subject: string;
  body: string;
}): string {
  const enc = (s: string) => encodeURIComponent(s.replace(/\r\n|\r|\n/g, '\r\n'));
  const fields = [
    ...(subject === '' ? [] : [`subject=${enc(subject)}`]),
    ...(body === '' ? [] : [`body=${enc(body)}`]),
  ];
  return `mailto:${to === undefined ? '' : encodeURIComponent(to).replace(/%40/g, '@')}${fields.length === 0 ? '' : `?${fields.join('&')}`}`;
}

/** What "Copy" puts on the clipboard: the subject, a blank line and the body (the body alone without one). */
export function draftText(d: Pick<Draft, 'subject' | 'body'>): string {
  return d.subject === '' ? d.body : `${d.subject}\n\n${d.body}`;
}

/** A draft's target as mark_sent names it: the person or the organisation it is for. */
export function draftTarget(
  d: Pick<Draft, 'personId' | 'organisationId'>,
): { personId: string } | { organisationId: string } | null {
  if (d.personId !== undefined) return { personId: d.personId };
  if (d.organisationId !== undefined) return { organisationId: d.organisationId };
  return null;
}
