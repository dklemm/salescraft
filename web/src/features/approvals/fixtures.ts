// Proposals as the API answers them (docs/SPEC.md R-3.13.7), for the screens' tests.
import type { Schemas } from '../../api/client';
import { LINE_A } from '../../test/fakeApi';
import type { ListedProposal, Proposal } from './api';

export const AGENT_ID = '01900000-0000-7000-8000-0000000000a1';
export const DEAL_ID = '01900000-0000-7000-8000-0000000000d1';

/** A pending deal.move by Triage, proposed two hours before `now`, expiring in seven days. */
export function listed(over: Partial<ListedProposal> = {}, now = new Date()): ListedProposal {
  const at = (hours: number) => new Date(now.getTime() + hours * 3_600_000).toISOString();
  return {
    id: '01900000-0000-7000-8000-0000000000f1',
    agentId: AGENT_ID,
    agentName: 'Triage',
    businessLines: [LINE_A.id],
    command: 'deal.move',
    createdAt: at(-2),
    expiresAt: at(7 * 24 - 2),
    inputBytes: 80,
    inputSummary: { dealId: DEAL_ID, stageId: 's-2' },
    preview: {
      entities: [{ type: 'deal', id: DEAL_ID, businessLine: LINE_A.id }],
      result: { id: DEAL_ID, changes: [{ field: 'title', from: 'Old title', to: 'New title' }] },
    },
    rationale: 'The customer signed the proposal yesterday.',
    status: 'pending',
    ...over,
  };
}

/** The whole proposal of a listed one, its input included. */
export function full(p: ListedProposal, input: unknown = p.inputSummary): Proposal {
  const rest: Partial<ListedProposal> = { ...p };
  delete rest.inputBytes;
  delete rest.inputSummary;
  return { ...(rest as Omit<ListedProposal, 'inputBytes' | 'inputSummary'>), input };
}

export type Entity = Schemas['EntityRef'];
