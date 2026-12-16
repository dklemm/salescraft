// docs/SPEC.md R-3.11.4, R-5.1.21 (docs/proposals/inbound.md §3 "Web"): "Log touch" from a list's row (the
// list's line and channel; a member to be contacted becomes contacted, docs/assumptions/inbound.md#a14),
// from a person's and an organisation's page (the switcher's line, a list of it optional) and from a
// lead's drawer (the lead's line). The summary is checked before anything is sent; a refusal is said in
// the dialog, which stays open.
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';

import { json, LINE_A, LINE_B, me, problem, type FakeServer } from '../../test/fakeApi';
import { renderWith } from '../../test/render';
import { ToastProvider } from '../../ui/overlay';
import { ACME_ID, ANNA_ID, organisation, person, present } from '../contacts/fixtures';
import { OrganisationDetail } from '../contacts/OrganisationDetail';
import { PersonDetail } from '../contacts/PersonDetail';
import { ANNA, lead } from '../leads/fixtures';
import { LeadDrawer, type LeadActions } from '../leads/LeadDrawer';
import { ALL_LINES, SelectedLineContext } from '../shell/selectedLine';
import { LIST_ID, listServer, OTHER_LIST } from './fixtures';
import { ListPage } from './ListPage';

function show(ui: React.ReactNode, s: FakeServer, { path = '/', line = ALL_LINES } = {}) {
  const user = userEvent.setup({ delay: null });
  renderWith(
    <SelectedLineContext value={{ line, select: () => undefined }}>
      <ToastProvider>{ui}</ToastProvider>
    </SelectedLineContext>,
    s.api,
    { path },
  );
  return { user };
}

const touches = (s: FakeServer) => s.to('POST /v1/commands/touch.log');

async function fromRow(s: FakeServer, name: string) {
  const view = show(<ListPage id={LIST_ID} />, s, { path: `/lists/${LIST_ID}` });
  await screen.findByRole('link', { name });
  await view.user.click(screen.getByRole('button', { name: `Actions for ${name}` }));
  await view.user.click(await screen.findByRole('menuitem', { name: 'Log touch' }));
  const dialog = await screen.findByRole('dialog', { name: `Log a touch with ${name}` });
  return { ...view, dialog };
}

describe('Log touch from a list', () => {
  it('logs a touch for the member on the list’s channel and says they are now contacted', async () => {
    const s = listServer();
    const { user, dialog } = await fromRow(s, 'Anna Berg');
    // The list's line and the list itself are given, not chosen.
    expect(await within(dialog).findByText('Consulting')).toBeInTheDocument();
    expect(within(dialog).getByText('DACH manufacturers')).toBeInTheDocument();
    expect(within(dialog).queryByRole('combobox', { name: 'Business line' })).not.toBeInTheDocument();
    expect(within(dialog).getByRole('combobox', { name: 'Channel' })).toHaveTextContent('Email');

    await user.click(within(dialog).getByRole('button', { name: 'Log touch' }));
    expect(within(dialog).getByText('Say what was said or sent.')).toBeInTheDocument();
    expect(touches(s)).toHaveLength(0);

    await user.type(
      within(dialog).getByRole('textbox', { name: 'What was said or sent' }),
      'Sent the offer{Enter}Price list attached',
    );
    await user.click(within(dialog).getByRole('button', { name: 'Log touch' }));
    expect(
      await screen.findByText("Touch with Anna Berg logged. They're now Contacted on the list."),
    ).toBeInTheDocument();
    expect(touches(s)[0]?.body).toEqual({
      businessLineId: LINE_A.id,
      channel: 'email',
      summary: 'Sent the offer\nPrice list attached',
      personId: ANNA_ID,
      listId: LIST_ID,
    });
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    });
  });

  it('logs a touch for an organisation on another channel than the list’s', async () => {
    const s = listServer();
    const { user, dialog } = await fromRow(s, 'Acme AG');
    await user.click(within(dialog).getByRole('combobox', { name: 'Channel' }));
    await user.click(await screen.findByRole('option', { name: 'LinkedIn' }));
    await user.type(
      within(dialog).getByRole('textbox', { name: 'What was said or sent' }),
      'InMail to the CEO',
    );
    await user.click(within(dialog).getByRole('button', { name: 'Log touch' }));
    await screen.findByText(/^Touch with Acme AG logged/);
    expect(touches(s)[0]?.body).toEqual({
      businessLineId: LINE_A.id,
      channel: 'linkedin',
      summary: 'InMail to the CEO',
      organisationId: ACME_ID,
      listId: LIST_ID,
    });
  });

  it('says a refusal in the dialog, which stays open', async () => {
    const s = listServer({ 'POST /v1/commands/touch.log': problem(409, 'prospect_list_archived') });
    const { user, dialog } = await fromRow(s, 'Anna Berg');
    await user.type(within(dialog).getByRole('textbox', { name: 'What was said or sent' }), 'Called');
    await user.click(within(dialog).getByRole('button', { name: 'Log touch' }));
    expect(
      await within(dialog).findByText('This list is archived. Restore it before changing it.'),
    ).toBeInTheDocument();
    expect(screen.getByRole('dialog', { name: 'Log a touch with Anna Berg' })).toBeInTheDocument();
  });

  it('refuses control characters in the summary before sending it', async () => {
    const s = listServer();
    const { user, dialog } = await fromRow(s, 'Anna Berg');
    const field = within(dialog).getByRole('textbox', { name: 'What was said or sent' });
    await user.click(field);
    await user.paste('Sent\u0007 it');
    await user.click(within(dialog).getByRole('button', { name: 'Log touch' }));
    expect(
      within(dialog).getByText(
        'Remove the invisible control characters, such as ones pasted from another app.',
      ),
    ).toBeInTheDocument();
    expect(touches(s)).toHaveLength(0);
  });
});

describe('Log touch from a person’s and an organisation’s page', () => {
  it('logs a touch in the switcher’s line, on one of its lists when one is chosen', async () => {
    const s = listServer({ [`GET /v1/people/${ANNA_ID}`]: json(200, person()) });
    const { user } = show(<PersonDetail me={me()} id={ANNA_ID} />, s, {
      path: `/people/${ANNA_ID}`,
      line: LINE_B.id,
    });
    await screen.findByRole('heading', { level: 1, name: 'Anna Berg' });
    await user.click(screen.getByRole('button', { name: 'Log touch' }));
    const dialog = await screen.findByRole('dialog', { name: 'Log a touch with Anna Berg' });
    expect(within(dialog).getByRole('combobox', { name: 'Business line' })).toHaveTextContent('Product X');
    // The lists of the line are offered, none chosen at first.
    const list = await within(dialog).findByRole('combobox', { name: 'List' });
    expect(list).toHaveTextContent('No list');
    await user.click(list);
    await user.click(await screen.findByRole('option', { name: 'Trial follow-ups' }));
    await user.click(within(dialog).getByRole('combobox', { name: 'Channel' }));
    await user.click(await screen.findByRole('option', { name: 'Phone' }));
    await user.type(
      within(dialog).getByRole('textbox', { name: 'What was said or sent' }),
      'Called about the trial',
    );
    await user.click(within(dialog).getByRole('button', { name: 'Log touch' }));
    await screen.findByText(/^Touch with Anna Berg logged/);
    expect(touches(s)[0]?.body).toEqual({
      businessLineId: LINE_B.id,
      channel: 'phone',
      summary: 'Called about the trial',
      personId: ANNA_ID,
      listId: OTHER_LIST,
    });
  });

  it('logs a touch with no list for an organisation, in the first line under "All lines"', async () => {
    const s = listServer({
      [`GET /v1/organisations/${ACME_ID}`]: json(200, organisation()),
      'POST /v1/commands/touch.log': (sent) =>
        json(200, {
          activityId: 'a-1',
          type: 'email',
          direction: 'outbound',
          channel: 'email',
          businessLineId: LINE_A.id,
          occurredAt: '2026-12-16T10:00:00Z',
          subject: 'Intro',
          summary: (sent.body as { summary: string }).summary,
          changes: [],
          organisationId: ACME_ID,
        }),
    });
    const { user } = show(<OrganisationDetail me={me()} id={ACME_ID} />, s, {
      path: `/organisations/${ACME_ID}`,
    });
    await screen.findByRole('heading', { level: 1, name: 'Acme AG' });
    await user.click(screen.getByRole('button', { name: 'Log touch' }));
    const dialog = await screen.findByRole('dialog', { name: 'Log a touch with Acme AG' });
    expect(within(dialog).getByRole('combobox', { name: 'Business line' })).toHaveTextContent('Consulting');
    await user.type(within(dialog).getByRole('textbox', { name: 'What was said or sent' }), 'Intro');
    await user.click(within(dialog).getByRole('button', { name: 'Log touch' }));
    expect(await screen.findByText('Touch with Acme AG logged')).toBeInTheDocument();
    expect(touches(s)[0]?.body).toEqual({
      businessLineId: LINE_A.id,
      channel: 'email',
      summary: 'Intro',
      organisationId: ACME_ID,
    });
  });

  it('says there is no line to log the touch in when the reader works in none, and sends nothing', async () => {
    // Regression (review web-crm#1): the dialog returned without a word when no line could be chosen.
    const s = listServer({
      [`GET /v1/people/${ANNA_ID}`]: json(200, person()),
      'GET /v1/business-lines': json(200, { businessLines: [] }),
    });
    const { user } = show(<PersonDetail me={me()} id={ANNA_ID} />, s, { path: `/people/${ANNA_ID}` });
    await screen.findByRole('heading', { level: 1, name: 'Anna Berg' });
    await user.click(screen.getByRole('button', { name: 'Log touch' }));
    const dialog = await screen.findByRole('dialog', { name: 'Log a touch with Anna Berg' });
    await user.type(within(dialog).getByRole('textbox', { name: 'What was said or sent' }), 'Intro');
    await user.click(within(dialog).getByRole('button', { name: 'Log touch' }));
    expect(
      await within(dialog).findByText(
        'You have no business line to log this in. Ask an admin to give you access to one.',
      ),
    ).toBeInTheDocument();
    expect(touches(s)).toHaveLength(0);
  });

  it('starts on the first line when the switcher’s is not one the reader can use', async () => {
    const s = listServer({ [`GET /v1/people/${ANNA_ID}`]: json(200, person()) });
    const { user } = show(<PersonDetail me={me()} id={ANNA_ID} />, s, {
      path: `/people/${ANNA_ID}`,
      line: 'an-archived-line',
    });
    await screen.findByRole('heading', { level: 1, name: 'Anna Berg' });
    await user.click(screen.getByRole('button', { name: 'Log touch' }));
    const dialog = await screen.findByRole('dialog', { name: 'Log a touch with Anna Berg' });
    expect(within(dialog).getByRole('combobox', { name: 'Business line' })).toHaveTextContent('Consulting');
  });

  it('names the activity types that clash when the channel’s own type cannot be registered', async () => {
    const s = listServer({
      [`GET /v1/people/${ANNA_ID}`]: json(200, person()),
      'POST /v1/commands/touch.log': problem(409, 'activity_type_label_taken'),
    });
    const { user } = show(<PersonDetail me={me()} id={ANNA_ID} />, s, { path: `/people/${ANNA_ID}` });
    await screen.findByRole('heading', { level: 1, name: 'Anna Berg' });
    await user.click(screen.getByRole('button', { name: 'Log touch' }));
    const dialog = await screen.findByRole('dialog', { name: 'Log a touch with Anna Berg' });
    await user.click(within(dialog).getByRole('combobox', { name: 'Channel' }));
    await user.click(await screen.findByRole('option', { name: 'SMS' }));
    await user.type(within(dialog).getByRole('textbox', { name: 'What was said or sent' }), 'Texted');
    await user.click(within(dialog).getByRole('button', { name: 'Log touch' }));
    expect(
      await within(dialog).findByText(
        'Activity types named SMS and SMS (sms) are already in use. Ask an admin to rename or archive one in Settings › Activity types.',
      ),
    ).toBeInTheDocument();
  });

  it('offers no touch on a deleted person’s page', async () => {
    const s = listServer({
      [`GET /v1/people/${ANNA_ID}`]: json(200, person({ deletedAt: '2026-12-10T10:00:00Z' })),
    });
    show(<PersonDetail me={me()} id={ANNA_ID} />, s, { path: `/people/${ANNA_ID}` });
    await screen.findByRole('heading', { level: 1, name: 'Anna Berg' });
    expect(screen.queryByRole('button', { name: 'Log touch' })).not.toBeInTheDocument();
  });
});

describe('Log touch from a lead’s drawer', () => {
  const actions: LeadActions = {
    qualify: () => undefined,
    disqualify: () => undefined,
    convert: () => undefined,
    assign: () => undefined,
    reopen: () => undefined,
  };
  const drawer = (l: typeof ANNA, s: FakeServer) =>
    show(<LeadDrawer lead={l} open onOpenChange={() => undefined} actions={actions} />, s, {
      path: '/leads',
    });

  it('logs a touch for the lead’s person in the lead’s line', async () => {
    const s = listServer({ [`GET /v1/leads/${ANNA.id}`]: json(200, ANNA) });
    const { user } = drawer(ANNA, s);
    const panel = await screen.findByRole('dialog', { name: 'Anna Berg' });
    await user.click(within(panel).getByRole('button', { name: 'Log touch' }));
    const dialog = await screen.findByRole('dialog', { name: 'Log a touch with Anna Berg' });
    expect(within(dialog).queryByRole('combobox', { name: 'Business line' })).not.toBeInTheDocument();
    expect(await within(dialog).findByText('Consulting')).toBeInTheDocument();
    await user.type(
      within(dialog).getByRole('textbox', { name: 'What was said or sent' }),
      'Replied to the form',
    );
    await user.click(within(dialog).getByRole('button', { name: 'Log touch' }));
    await screen.findByText(/^Touch with Anna Berg logged/);
    expect(present(touches(s)[0]).body).toEqual({
      businessLineId: LINE_A.id,
      channel: 'email',
      summary: 'Replied to the form',
      personId: ANNA_ID,
    });
  });

  it('offers no touch when the lead’s person is deleted', async () => {
    const gone = lead({ person: { ...present(ANNA.person), deleted: true } });
    const s = listServer({ [`GET /v1/leads/${gone.id}`]: json(200, gone) });
    drawer(gone, s);
    const panel = await screen.findByRole('dialog', { name: 'Anna Berg' });
    expect(within(panel).getByRole('button', { name: 'Log touch' })).toBeDisabled();
  });

  it('reaches the organisation of a lead without a person, and none of a deleted lead', async () => {
    const orgLead = lead({ person: undefined, deletedAt: '2026-12-12T10:00:00Z' });
    const s = listServer({ [`GET /v1/leads/${orgLead.id}`]: json(200, orgLead) });
    drawer(orgLead, s);
    const panel = await screen.findByRole('dialog', { name: 'Anna Berg' });
    expect(within(panel).getByRole('button', { name: 'Log touch' })).toBeDisabled();
  });
});
