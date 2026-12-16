// The Approvals queue's reads and writes (docs/SPEC.md R-3.13.7, R-5.1.24) as TanStack Query hooks over
// the generated client, and the pure pieces the queue shows: what a proposal's preview says changed, the
// record it is about, and approving a selection one command at a time.
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { call, sendCommand, type Schemas } from '../../api/client';
import { useApi } from '../../api/context';
import { queryString } from '../../app/router';

export type ListedProposal = Schemas['ListedProposal'];
export type Proposal = Schemas['Proposal'];
export type ProposalStatus = Proposal['status'];
type EntityRef = Schemas['EntityRef'];
type Change = Schemas['Change'];

export const STATUSES: readonly ProposalStatus[] = ['pending', 'approved', 'rejected', 'expired'];

/** The filters of the queue, as its address keeps them (`?status=&agent=&line=&command=&insight=`). */
export interface ProposalFilters {
  status?: ProposalStatus | undefined;
  agent?: string | undefined;
  businessLine?: string | undefined;
  command?: string | undefined;
}

/** Where the queue is. */
export const APPROVALS_PATH = '/approvals';

/** The queue filtered to an agent or a line, as its address keeps them (ApprovalsPage's filtersOf reads them). */
export function approvalsPath(
  filters: { agent?: string | undefined; line?: string | undefined } = {},
): string {
  return `${APPROVALS_PATH}${queryString({ agent: filters.agent, line: filters.line })}`;
}

export const proposalKeys = {
  root: ['proposals'] as const,
  list: (f: ProposalFilters) => ['proposals', 'list', f] as const,
  one: (id: string) => ['proposals', 'one', id] as const,
  /** The pending proposals the navigation's badge and Today count. */
  pending: ['proposals', 'pending'] as const,
  /** The pending proposals of one agent, which Settings › Agents counts. */
  pendingOf: (agent: string) => ['proposals', 'pending-of', agent] as const,
};

/** How many proposals a page of the queue holds. */
const PAGE = 50;

/** The proposals of the lines the reader may all work in: pending (not expired) first, each oldest first. */
export function useProposals(filters: ProposalFilters) {
  const api = useApi();
  return useInfiniteQuery({
    queryKey: proposalKeys.list(filters),
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) =>
      call(
        api.GET('/v1/proposals', {
          params: {
            query: {
              limit: PAGE,
              ...(filters.status !== undefined && { status: filters.status }),
              ...(filters.agent !== undefined && { agent: filters.agent }),
              ...(filters.businessLine !== undefined && { businessLine: filters.businessLine }),
              ...(filters.command !== undefined && { command: filters.command }),
              ...(pageParam !== undefined && { cursor: pageParam }),
            },
          },
        }),
      ),
    getNextPageParam: (page) => page.nextCursor,
  });
}

/** The most pending proposals the badge and Today read; more show as "99+". */
export const PENDING_READ = 100;

/** The pending proposals, oldest first: up to PENDING_READ, and whether there are more. */
export function usePendingProposals(enabled = true) {
  const api = useApi();
  return useQuery({
    queryKey: proposalKeys.pending,
    queryFn: async () => {
      const page = await call(
        api.GET('/v1/proposals', { params: { query: { status: 'pending', limit: PENDING_READ } } }),
      );
      return { proposals: page.proposals, more: page.nextCursor !== undefined };
    },
    enabled,
  });
}

/** How many proposals of an agent wait: up to PENDING_READ, and whether there are more. */
export function useAgentPending(agent: string) {
  const api = useApi();
  return useQuery({
    queryKey: proposalKeys.pendingOf(agent),
    queryFn: async () => {
      const page = await call(
        api.GET('/v1/proposals', { params: { query: { status: 'pending', agent, limit: PENDING_READ } } }),
      );
      return { count: page.proposals.length, more: page.nextCursor !== undefined };
    },
  });
}

/** One proposal with its whole input. */
export function useProposal(id: string | null) {
  const api = useApi();
  return useQuery({
    queryKey: proposalKeys.one(id ?? ''),
    queryFn: () => call(api.GET('/v1/proposals/{id}', { params: { path: { id: id ?? '' } } })),
    enabled: id !== null,
  });
}

/**
 * Approves a proposal: its command runs as the agent. It may change any record the agent proposed to
 * change, so every answer the app holds is read again afterwards, whether it ran or was refused (a
 * version conflict means the queue's copy is stale too).
 */
export function useApprove() {
  const api = useApi();
  const client = useQueryClient();
  return useMutation({
    mutationFn: (proposalId: string) =>
      sendCommand(api, '/v1/commands/proposal.approve', { body: { proposalId } }),
    onSettled: () => client.invalidateQueries(),
  });
}

/** Rejects a proposal, with the reason the agent may read (none when blank). */
export function useReject() {
  const api = useApi();
  const client = useQueryClient();
  return useMutation({
    mutationFn: ({ proposalId, reason }: { proposalId: string; reason: string }) =>
      sendCommand(api, '/v1/commands/proposal.reject', {
        body: { proposalId, ...(reason.trim() !== '' && { reason: reason.trim() }) },
      }),
    onSettled: () => client.invalidateQueries({ queryKey: proposalKeys.root }),
  });
}

/** The most characters a rejection's reason holds (R-3.13.7). */
export const REASON_MAX = 1000;

/** Whether a proposal can still be decided: pending and not past its expiry at `now`. */
export function decidable(p: Pick<ListedProposal, 'status' | 'expiresAt'>, now: Date): boolean {
  return p.status === 'pending' && Date.parse(p.expiresAt) > now.getTime();
}

function isChange(value: unknown): value is Change {
  return (
    typeof value === 'object' &&
    value !== null &&
    'field' in value &&
    typeof value.field === 'string' &&
    'from' in value &&
    'to' in value
  );
}

/**
 * What the preview says the command changes, field by field (an update's `changes`, from and to), or
 * null when its answer holds none (a command that creates or merges): the input is shown instead.
 */
export function previewChanges(result: unknown): Change[] | null {
  if (typeof result !== 'object' || result === null || !('changes' in result)) return null;
  const changes = result.changes;
  if (!Array.isArray(changes) || changes.length === 0) return null;
  return changes.every(isChange) ? changes : null;
}

/** The kinds of record the queue links to, in the order it prefers them. */
const LINKED = ['deal', 'person', 'organisation', 'lead'] as const;
export type LinkedKind = (typeof LINKED)[number];

/** The record a proposal is about: the first of its preview's records the app has a page for. */
export function recordOf(entities: readonly EntityRef[]): (EntityRef & { type: LinkedKind }) | null {
  for (const kind of LINKED) {
    const found = entities.find((e) => e.type === kind);
    if (found !== undefined) return { ...found, type: kind };
  }
  return null;
}

/**
 * The input's fields as name and text, in their order, for a command whose preview holds no changes.
 * A string is shown as it is; anything else as its JSON. Data, never markup: the screen escapes it.
 */
export function inputFields(input: unknown): { name: string; text: string }[] {
  if (typeof input !== 'object' || input === null || Array.isArray(input)) return [];
  return Object.entries(input as Record<string, unknown>).map(([name, value]) => ({
    name,
    // JSON has no undefined, but a field left undefined must not lose its row (JSON.stringify answers
    // undefined for it).
    text: typeof value === 'string' ? value : value === undefined ? '' : JSON.stringify(value),
  }));
}

/** How approving one proposal of a selection ended. */
export type Outcome = { kind: 'approved' } | { kind: 'failed'; error: unknown };

/**
 * Approves the proposals one after the other, each its own command, so one refusal does not stop the
 * others (docs/proposals/agents.md §3.8 "Shift+A"); `progress` is told after each. Answers each one's
 * outcome by id.
 */
export async function approveEach(
  ids: readonly string[],
  approve: (id: string) => Promise<unknown>,
  progress: (done: number, outcomes: ReadonlyMap<string, Outcome>) => void = () => undefined,
): Promise<Map<string, Outcome>> {
  const outcomes = new Map<string, Outcome>();
  for (const id of ids) {
    try {
      await approve(id);
      outcomes.set(id, { kind: 'approved' });
    } catch (error) {
      outcomes.set(id, { kind: 'failed', error });
    }
    progress(outcomes.size, outcomes);
  }
  return outcomes;
}
