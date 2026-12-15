// docs/SPEC.md R-3.5.4, R-5.1.18 (docs/proposals/inbound.md §3 "Web", §5 "convert dialog per motion type"):
// converting a lead opens a deal in a pipeline of the lead's line (its target pipeline, else the first),
// in a stage (the first), with the lead's title unless another is typed, and the value fields of the
// pipeline's motion type; one lead.convert with the version read, then "Open deal". A refusal is said in
// the dialog, which stays open.
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';

import { json, LINE_A, problem, type FakeServer } from '../../test/fakeApi';
import { renderWith } from '../../test/render';
import { ToastProvider } from '../../ui/overlay';
import { present } from '../contacts/fixtures';
import { deal, LEAD, PROPOSAL } from '../deals/fixtures';
import { ConvertDialog, startPipeline } from './ConvertDialog';
import {
  ANNA,
  ANNA_LEAD,
  GENERIC_PIPELINE,
  leadServer,
  PIPELINE_ID,
  PIPELINES,
  SAAS_PIPELINE,
} from './fixtures';

const DEAL_ID = '01900000-0000-7000-8000-000000000131';

function show(s: FakeServer = leadServer(), lead = ANNA) {
  const user = userEvent.setup({ delay: null });
  const onOpenChange = vi.fn();
  renderWith(
    <ToastProvider>
      <ConvertDialog lead={lead} open onOpenChange={onOpenChange} />
    </ToastProvider>,
    s.api,
    { path: '/leads' },
  );
  return { user, onOpenChange };
}

const dialog = () => screen.getByRole('dialog', { name: 'Convert “Anna Berg” to a deal' });
const converts = (s: FakeServer) => s.to('POST /v1/commands/lead.convert');
const converted = (extra: object = {}) =>
  json(200, {
    ...ANNA,
    status: 'converted',
    convertedDealId: DEAL_ID,
    changes: [],
    deal: deal({ id: DEAL_ID, title: 'Anna Berg', ...extra }),
  });

/** Amounts are read once the currency's decimals are known (MoneyInput). */
async function currenciesLoaded() {
  await waitFor(() => {
    expect(within(dialog()).getByRole('combobox', { name: /^Currency/ })).toBeEnabled();
  });
}

async function choosePipeline(user: ReturnType<typeof userEvent.setup>, name: string) {
  await user.click(within(dialog()).getByRole('combobox', { name: 'Pipeline' }));
  await user.click(await screen.findByRole('option', { name }));
}

describe('ConvertDialog', () => {
  it('starts from the lead’s target pipeline, else the line’s first', () => {
    const ofLine = PIPELINES.filter((p) => p.businessLineId === LINE_A.id);
    expect(startPipeline(ofLine, SAAS_PIPELINE)?.id).toBe(SAAS_PIPELINE);
    expect(startPipeline(ofLine, undefined)?.id).toBe(PIPELINE_ID);
    expect(startPipeline(ofLine, 'archived-or-gone')?.id).toBe(PIPELINE_ID);
    expect(startPipeline([], undefined)).toBeUndefined();
  });

  it('converts into the first pipeline and stage with the lead’s title, then opens the deal', async () => {
    const s = leadServer({ 'POST /v1/commands/lead.convert': converted() });
    const { user, onOpenChange } = show(s);
    await waitFor(() => {
      expect(within(dialog()).getByRole('combobox', { name: 'Pipeline' })).toHaveTextContent(
        'Consulting projects',
      );
    });
    // Only the pipelines of the lead's line are offered.
    await user.click(within(dialog()).getByRole('combobox', { name: 'Pipeline' }));
    expect((await screen.findAllByRole('option')).map((o) => o.textContent)).toEqual([
      'Consulting projects',
      'Subscriptions',
      'Other sales',
    ]);
    await user.keyboard('{Escape}');
    expect(within(dialog()).getByRole('combobox', { name: 'Stage' })).toHaveTextContent('Lead');
    expect(within(dialog()).getByRole('textbox', { name: 'Deal title' })).toHaveValue('Anna Berg');
    await user.click(within(dialog()).getByRole('button', { name: 'Convert' }));

    const done = await screen.findByRole('dialog', { name: '“Anna Berg” is now a deal' });
    const sent = present(converts(s)[0]);
    expect(sent.body).toEqual({ leadId: ANNA_LEAD, pipelineId: PIPELINE_ID, stageId: LEAD });
    expect(sent.headers.get('If-Match')).toBe('"3"');
    await user.click(within(done).getByRole('button', { name: 'Open deal' }));
    expect(window.location.pathname).toBe(`/deals/${DEAL_ID}`);
    expect(onOpenChange).toHaveBeenCalledWith(false);
  });

  it('goes back to the leads from the converted dialog without opening the deal', async () => {
    const s = leadServer({ 'POST /v1/commands/lead.convert': converted() });
    const { user, onOpenChange } = show(s);
    await waitFor(() => {
      expect(within(dialog()).getByRole('combobox', { name: 'Pipeline' })).toHaveTextContent(
        'Consulting projects',
      );
    });
    await user.click(within(dialog()).getByRole('button', { name: 'Convert' }));
    const done = await screen.findByRole('dialog', { name: '“Anna Berg” is now a deal' });
    await user.click(within(done).getByRole('button', { name: 'Back to leads' }));
    expect(onOpenChange).toHaveBeenCalledWith(false);
    expect(window.location.pathname).toBe('/leads');
  });

  it('sends a consulting deal’s fee, another stage and a title of its own', async () => {
    const s = leadServer({ 'POST /v1/commands/lead.convert': converted() });
    const { user } = show(s);
    await waitFor(() => {
      expect(within(dialog()).getByRole('combobox', { name: 'Fee type' })).toBeInTheDocument();
    });
    await currenciesLoaded();
    await user.click(within(dialog()).getByRole('combobox', { name: 'Stage' }));
    await user.click(await screen.findByRole('option', { name: 'Proposal' }));
    const titleBox = within(dialog()).getByRole('textbox', { name: 'Deal title' });
    await user.clear(titleBox);
    await user.click(within(dialog()).getByRole('button', { name: 'Convert' }));
    expect(within(dialog()).getByText('Give the deal a title.')).toBeInTheDocument();
    expect(converts(s)).toHaveLength(0);
    await user.type(titleBox, ' Acme pilot ');
    await user.click(within(dialog()).getByRole('combobox', { name: 'Fee type' }));
    await user.click(await screen.findByRole('option', { name: 'Fixed fee' }));
    await user.type(within(dialog()).getByRole('textbox', { name: 'Fixed fee' }), '9,000');
    expect(
      within(within(dialog()).getByRole('region', { name: 'Value' })).getByText('€9,000.00'),
    ).toBeInTheDocument();
    await user.click(within(dialog()).getByRole('button', { name: 'Convert' }));
    await screen.findByRole('dialog', { name: '“Anna Berg” is now a deal' });
    expect(converts(s)[0]?.body).toEqual({
      leadId: ANNA_LEAD,
      pipelineId: PIPELINE_ID,
      stageId: PROPOSAL,
      title: 'Acme pilot',
      motion: { feeType: 'fixed', fixedFeeMinor: 900_000 },
    });
  });

  it('shows a SaaS pipeline’s fields, starting from the lead’s target pipeline', async () => {
    const s = leadServer({ 'POST /v1/commands/lead.convert': converted() });
    const { user } = show(s, { ...ANNA, targetPipelineId: SAAS_PIPELINE });
    const mrr = await within(dialog()).findByRole('textbox', { name: 'MRR' });
    await currenciesLoaded();
    expect(within(dialog()).queryByRole('combobox', { name: 'Fee type' })).toBeNull();
    expect(within(dialog()).getByRole('combobox', { name: 'Stage' })).toHaveTextContent('Trial');
    await user.type(mrr, '1,000');
    await user.type(within(dialog()).getByRole('textbox', { name: 'Seats' }), '5');
    await user.click(within(dialog()).getByRole('button', { name: 'Convert' }));
    await screen.findByRole('dialog', { name: '“Anna Berg” is now a deal' });
    expect(converts(s)[0]?.body).toMatchObject({
      pipelineId: SAAS_PIPELINE,
      motion: { mrrMinor: 100_000, seats: 5 },
    });
  });

  it('starts another motion’s fields empty when the pipeline changes', async () => {
    const s = leadServer({ 'POST /v1/commands/lead.convert': converted() });
    const { user } = show(s);
    await waitFor(() => {
      expect(within(dialog()).getByRole('combobox', { name: 'Fee type' })).toBeInTheDocument();
    });
    await currenciesLoaded();
    await user.click(within(dialog()).getByRole('combobox', { name: 'Fee type' }));
    await user.click(await screen.findByRole('option', { name: 'Fixed fee' }));
    await user.type(within(dialog()).getByRole('textbox', { name: 'Fixed fee' }), '9,000');
    await choosePipeline(user, 'Other sales');
    const amount = within(dialog()).getByRole('textbox', { name: 'Amount' });
    expect(amount).toHaveValue('');
    expect(within(dialog()).getByRole('combobox', { name: 'Stage' })).toHaveTextContent('Talking');
    await user.type(amount, '2,500');
    await user.click(within(dialog()).getByRole('button', { name: 'Convert' }));
    await screen.findByRole('dialog', { name: '“Anna Berg” is now a deal' });
    expect(converts(s)[0]?.body).toEqual({
      leadId: ANNA_LEAD,
      pipelineId: GENERIC_PIPELINE,
      stageId: '01900000-0000-7000-8000-000000000114',
      motion: { amountMinor: 250_000 },
    });
  });

  it.each([
    [422, 'lead_no_pipeline', 'This business line has no pipeline to open the deal in.'],
    [409, 'lead_status_conflict', 'Someone else moved this lead first.'],
    [409, 'version_conflict', 'Someone else changed this lead in the meantime.'],
    [422, 'pipeline_archived', "Choose a pipeline of this lead's business line that is in use."],
  ])('says %s %s in the dialog, which stays open', async (status, code, message) => {
    const s = leadServer({ 'POST /v1/commands/lead.convert': problem(status, code) });
    const { user, onOpenChange } = show(s);
    await waitFor(() => {
      expect(within(dialog()).getByRole('combobox', { name: 'Pipeline' })).toHaveTextContent(
        'Consulting projects',
      );
    });
    await user.click(within(dialog()).getByRole('button', { name: 'Convert' }));
    expect(await within(dialog()).findByRole('alert')).toHaveTextContent(message);
    expect(onOpenChange).not.toHaveBeenCalled();
  });

  it('says when the line has no pipeline, and sends nothing', async () => {
    const s = leadServer({ 'GET /v1/pipelines': json(200, { pipelines: [] }) });
    const { user } = show(s);
    expect(
      await within(dialog()).findByText(
        'This business line has no pipeline yet. An owner or admin can add one in the settings.',
      ),
    ).toBeInTheDocument();
    await user.click(within(dialog()).getByRole('button', { name: 'Convert' }));
    expect(converts(s)).toHaveLength(0);
  });
});
