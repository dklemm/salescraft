// Pipelines, boards and deals as the API answers them, for the deal screens' tests (api/openapi.yaml).
import type { Schemas } from '../../api/client';
import { json, LINE_A, type FakeServer } from '../../test/fakeApi';
import { contactServer, deal, withOverrides, type Overrides } from '../contacts/fixtures';

export { deal };

export const PIPELINE_ID = '01900000-0000-7000-8000-0000000000e1';
export const LEAD = '01900000-0000-7000-8000-0000000000e2';
export const PROPOSAL = '01900000-0000-7000-8000-0000000000e3';
export const NEGOTIATION = '01900000-0000-7000-8000-0000000000e4';
export const ACME_DEAL = '01900000-0000-7000-8000-0000000000f1';
export const GLOBEX_DEAL = '01900000-0000-7000-8000-0000000000f2';
export const INITECH_DEAL = '01900000-0000-7000-8000-0000000000f3';
export const LOST_PRICE = '01900000-0000-7000-8000-0000000000a9';

const stage = (id: string, name: string, position: number, winProbability: number): Schemas['Stage'] => ({
  id,
  name,
  pipelineId: PIPELINE_ID,
  position,
  winProbability,
  rottingDays: 14,
  version: 1,
});

export const STAGES = [
  stage(LEAD, 'Lead', 1, 10),
  stage(PROPOSAL, 'Proposal', 2, 50),
  stage(NEGOTIATION, 'Negotiation', 3, 80),
];

export function pipeline(extra: Overrides<Schemas['Pipeline']> = {}): Schemas['Pipeline'] {
  return withOverrides(
    {
      id: PIPELINE_ID,
      businessLineId: LINE_A.id,
      name: 'Consulting projects',
      motionType: 'consulting',
      position: 1,
      stages: STAGES,
      version: 3,
      createdAt: '2026-12-01T10:00:00Z',
    },
    extra,
  );
}

/** A deal of the pipeline, in the Lead stage unless told otherwise. */
export function pipelineDeal(extra: Overrides<Schemas['Deal']> = {}): Schemas['Deal'] {
  return deal({ pipelineId: PIPELINE_ID, stageId: LEAD, motionType: 'consulting', ...extra });
}

export const ACME = pipelineDeal({
  id: ACME_DEAL,
  title: 'Acme rollout',
  organisationName: 'Acme AG',
  ownerId: 'user-olive',
  valueMinor: 1_200_000,
  weightedValueMinor: 120_000,
  version: 4,
  nextActivity: { id: 'act-1', subject: 'Call Anna', type: 'call', due: 'overdue', dueDate: '2026-12-10' },
  nextActivityMissing: false,
});
export const GLOBEX = pipelineDeal({
  id: GLOBEX_DEAL,
  title: 'Globex pilot',
  valueMinor: 800_000,
  weightedValueMinor: 80_000,
  version: 2,
  rotting: true,
  idleDays: 21,
});
export const INITECH = pipelineDeal({
  id: INITECH_DEAL,
  title: 'Initech audit',
  stageId: PROPOSAL,
  currency: 'USD',
  valueMinor: 500_000,
  weightedValueMinor: 250_000,
  version: 9,
  nextActivity: { id: 'act-2', subject: 'Send offer', type: 'email', due: 'today', dueDate: '2026-12-15' },
  nextActivityMissing: false,
});

/** The pipeline's board: Acme and Globex in Lead, Initech in Proposal, Negotiation empty. */
export function board(columns: Partial<Record<string, Schemas['Deal'][]>> = {}): Schemas['Board'] {
  const cards: Partial<Record<string, Schemas['Deal'][]>> = {
    [LEAD]: [ACME, GLOBEX],
    [PROPOSAL]: [INITECH],
    [NEGOTIATION]: [],
    ...columns,
  };
  const p = pipeline();
  return {
    pipeline: {
      id: p.id,
      businessLineId: p.businessLineId,
      name: p.name,
      motionType: p.motionType,
      version: p.version,
    },
    stages: STAGES.map((s) => {
      const deals = cards[s.id] ?? [];
      const currencies = [...new Set(deals.map((d) => d.currency))];
      return {
        stage: s,
        count: deals.length,
        totals: currencies.map((currency) => ({
          currency,
          valueMinor: deals.filter((d) => d.currency === currency).reduce((n, d) => n + d.valueMinor, 0),
          weightedValueMinor: deals
            .filter((d) => d.currency === currency)
            .reduce((n, d) => n + d.weightedValueMinor, 0),
        })),
        deals,
      };
    }),
  };
}

export const LOST_REASONS: Schemas['LostReason'][] = [
  { id: LOST_PRICE, label: 'Price', position: 1, version: 1, createdAt: '2026-12-01T10:00:00Z' },
  {
    id: '01900000-0000-7000-8000-0000000000aa',
    label: 'Timing',
    position: 2,
    version: 1,
    createdAt: '2026-12-01T10:00:00Z',
  },
];

/** A server answering everything the deal screens read. */
export function dealServer(routes: Parameters<typeof contactServer>[0] = {}): FakeServer {
  return contactServer({
    'GET /v1/pipelines': json(200, { pipelines: [pipeline()] }),
    [`GET /v1/pipelines/${PIPELINE_ID}/board`]: json(200, board()),
    'GET /v1/lost-reasons': json(200, { lostReasons: LOST_REASONS }),
    'GET /v1/products': json(200, { products: [] }),
    'GET /v1/currencies': json(200, {
      currencies: [
        { code: 'EUR', exponent: 2 },
        { code: 'USD', exponent: 2 },
        { code: 'JPY', exponent: 0 },
      ],
    }),
    ...routes,
  });
}
