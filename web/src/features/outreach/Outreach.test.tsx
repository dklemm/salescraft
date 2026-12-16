// docs/SPEC.md R-5.1.25 (docs/proposals/agents.md §3.8, §5 "Web"; §3.14): Settings › Outreach shows the
// rules in force in plain words under a banner saying they are a safety net, not legal advice; admins
// verify countries (a country by name and a required note) and remove a verification, add workspace
// rules that only deny and remove them. People's and organisations' pages and list members show the
// eligibility chips with each denying rule's explanation. A touch, a list addition or a draft marked
// sent that the rules refuse offers the override (a required reason, "Log anyway"), except for
// do-not-contact. The agents' drafts on a person's page and a list: copy, open in the mail app, mark
// sent, discard. The pure pieces (the refusal's parsing, the reason and key checks, the mail link) are
// property-tested.
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import fc from 'fast-check';
import { vi } from 'vitest';

import enOutreach from '../../i18n/locales/en-US/outreach.json';
import { json, LINE_A, me, problem, type FakeServer } from '../../test/fakeApi';
import { renderWith } from '../../test/render';
import { ToastProvider } from '../../ui/overlay';
import { ANNA_ID, BEN_ID, contactServer, organisation, ACME_ID, person, present } from '../contacts/fixtures';
import { OrganisationDetail } from '../contacts/OrganisationDetail';
import { PersonDetail } from '../contacts/PersonDetail';
import { ACME_ON_LIST, ANNA_ON_LIST, BEN_ON_LIST, LIST_ID, listServer } from '../lists/fixtures';
import { ListPage } from '../lists/ListPage';
import { ALL_LINES, SelectedLineContext } from '../shell/selectedLine';
import {
  denialOf,
  draftText,
  mailtoHref,
  noteProblem,
  OUTREACH_PATH,
  OutreachDenied,
  overrideProblem,
  validKey,
  type Draft,
  type Eligibility,
  type Rule,
  type VerifiedCountry,
} from './api';
import { OutreachSettings } from './OutreachSettings';
import { routes } from './routes';

const RULE_ID = '01900000-0000-7000-8000-000000000301';
const DRAFT_ID = '01900000-0000-7000-8000-000000000311';

const seeded = (over: Partial<Rule>): Rule => ({
  key: 'x',
  source: 'seeded',
  jurisdiction: 'any',
  countries: [],
  channels: [],
  bases: [],
  statuses: [],
  permanent: true,
  overridable: true,
  explanation: 'English text from the server',
  ...over,
});

const RULES: Rule[] = [
  seeded({ key: 'do-not-contact', statuses: ['do_not_contact'], overridable: false }),
  seeded({
    key: 'DACH-cold-email',
    jurisdiction: 'countries',
    countries: ['DE', 'AT', 'CH'],
    channels: ['email'],
    bases: ['cold'],
  }),
  seeded({
    key: 'unverified-cold-email',
    jurisdiction: 'unverified',
    channels: ['email'],
    bases: ['cold'],
    permanent: false,
  }),
  {
    ...seeded({
      key: 'no-cold-sms-FR',
      jurisdiction: 'countries',
      countries: ['FR'],
      channels: ['sms'],
      bases: ['cold'],
    }),
    source: 'workspace',
    id: RULE_ID,
    explanation: 'Our lawyer said so.',
    createdAt: '2026-12-12T10:00:00Z',
    createdBy: { kind: 'user', id: 'user-olive' },
  },
];

const FRANCE: VerifiedCountry = {
  id: '01900000-0000-7000-8000-000000000321',
  country: 'FR',
  note: 'Checked the CNIL guidance on B2B email.',
  verifiedAt: '2026-12-11T10:00:00Z',
  verifiedBy: { kind: 'user', id: 'user-olive' },
};

function settingsServer(): FakeServer {
  return contactServer({
    'GET /v1/outreach/rules': json(200, {
      ruleSet: { key: 'default', version: 1, description: 'The CRM’s rules' },
      rules: RULES,
    }),
    'GET /v1/outreach/verified-countries': json(200, { countries: [FRANCE] }),
    'POST /v1/commands/outreach.verify_country': json(200, { ...FRANCE, country: 'IS' }),
    'POST /v1/commands/outreach.unverify_country': json(200, { country: 'FR' }),
    'POST /v1/commands/outreach.add_rule': json(200, RULES[3]),
    'POST /v1/commands/outreach.remove_rule': json(200, RULES[3]),
  });
}

function show(ui: React.ReactNode, s: FakeServer, path: string, line = ALL_LINES) {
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

const showSettings = (s = settingsServer()) => ({ s, ...show(<OutreachSettings />, s, OUTREACH_PATH) });

/** The table's row that holds the text. */
function rowWith(table: HTMLElement, text: string): HTMLElement {
  const row = within(table)
    .getAllByRole('row')
    .find((r) => r.textContent.includes(text));
  if (row === undefined) throw new Error(`no row with ${text}`);
  return row;
}

/** Chooses a country by its name in a country picker (the picker's listbox, not the hidden select). */
async function chooseCountry(
  user: ReturnType<typeof userEvent.setup>,
  dialog: HTMLElement,
  label: string,
  name: string,
) {
  await user.click(within(dialog).getByRole('combobox', { name: label }));
  const listbox = await screen.findByRole('listbox');
  await user.click(within(listbox).getByRole('option', { name }));
}

describe('Settings › Outreach', () => {
  it('says the rules are a safety net, not legal advice', async () => {
    showSettings();
    expect(await screen.findByRole('note')).toHaveTextContent(
      /^These rules are a safety net, not legal advice\./,
    );
    // Pinned to the catalogue: the claim is the one the UI makes (CLAUDE.md "Claims match the code").
    expect(enOutreach.settings.safetyNet).toMatch(/safety net, not legal advice/);
  });

  it('lists the rules in force in plain words, the built-in ones explained by key', async () => {
    showSettings();
    const table = await screen.findByRole('table', { name: 'Rules in force' });
    await within(table).findByText('DACH-cold-email');
    const dach = rowWith(table, 'DACH-cold-email');
    expect(dach).toHaveTextContent(
      'Germany, Austria and Switzerland restrict unsolicited commercial email, to businesses as well as consumers.',
    );
    expect(dach).toHaveTextContent('Email');
    expect(dach).toHaveTextContent('Cold');
    expect(dach).toHaveTextContent('Germany, Austria, and Switzerland');
    expect(dach).toHaveTextContent('Built in');
    expect(dach).not.toHaveTextContent('English text from the server');
    const dnc = rowWith(table, 'do-not-contact');
    expect(dnc).toHaveTextContent('Every channel');
    expect(dnc).toHaveTextContent('Do not contact');
    expect(dnc).toHaveTextContent('No override');
    const unverified = rowWith(table, 'unverified-cold-email');
    expect(unverified).toHaveTextContent('Until verified');
    expect(unverified).toHaveTextContent("Countries you haven't verified");
    // A workspace rule: the admin's explanation as written, and only it can be removed.
    const own = rowWith(table, 'no-cold-sms-FR');
    expect(own).toHaveTextContent('Our lawyer said so.');
    expect(own).toHaveTextContent('Your workspace');
    expect(within(own).getByRole('button', { name: 'Actions for no-cold-sms-FR' })).toBeInTheDocument();
    expect(within(dach).queryByRole('button', { name: /^Actions/ })).not.toBeInTheDocument();
    expect(screen.getByText('Rule set default, version 1')).toBeInTheDocument();
  });

  it('removes a workspace rule after asking', async () => {
    const { s, user } = showSettings();
    await user.click(await screen.findByRole('button', { name: 'Actions for no-cold-sms-FR' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Remove rule' }));
    const confirm = await screen.findByRole('alertdialog', { name: 'Remove the rule no-cold-sms-FR?' });
    await user.click(within(confirm).getByRole('button', { name: 'Remove rule' }));
    expect(await screen.findByText('Rule no-cold-sms-FR removed')).toBeInTheDocument();
    expect(s.to('POST /v1/commands/outreach.remove_rule')[0]?.body).toEqual({ ruleId: RULE_ID });
  });

  it('lists the verified countries with what was checked, by whom, and removes a verification', async () => {
    const { s, user } = showSettings();
    const table = await screen.findByRole('table', { name: 'Verified countries' });
    await within(table).findByText('France');
    const row = rowWith(table, 'France');
    expect(row).toHaveTextContent('Checked the CNIL guidance on B2B email.');
    expect(await within(row).findByText('Olive on Dec 11, 2026')).toBeInTheDocument();
    await user.click(within(row).getByRole('button', { name: 'Actions for France' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Remove verification' }));
    const confirm = await screen.findByRole('alertdialog', { name: 'Remove the verification of France?' });
    expect(confirm).toHaveTextContent('Cold email to contacts in France is denied again.');
    await user.click(within(confirm).getByRole('button', { name: 'Remove verification' }));
    expect(await screen.findByText('France is no longer verified')).toBeInTheDocument();
    expect(s.to('POST /v1/commands/outreach.unverify_country')[0]?.body).toEqual({ country: 'FR' });
  });

  it('verifies a country with a required note, saying what is missing first', async () => {
    const { s, user } = showSettings();
    await user.click(await screen.findByRole('button', { name: 'Verify a country' }));
    const dialog = await screen.findByRole('dialog', { name: 'Verify a country' });
    await user.click(within(dialog).getByRole('button', { name: 'Verify' }));
    expect(within(dialog).getByText('Choose the country you checked.')).toBeInTheDocument();
    expect(within(dialog).getByText('Say what you checked.')).toBeInTheDocument();
    expect(s.to('POST /v1/commands/outreach.verify_country')).toHaveLength(0);
    await chooseCountry(user, dialog, 'Country', 'Iceland');
    await user.type(within(dialog).getByRole('textbox', { name: /^What you checked/ }), '  Asked counsel.  ');
    await user.click(within(dialog).getByRole('button', { name: 'Verify' }));
    expect(await screen.findByText('Iceland verified')).toBeInTheDocument();
    expect(s.to('POST /v1/commands/outreach.verify_country')[0]?.body).toEqual({
      country: 'IS',
      note: 'Asked counsel.',
    });
  });

  it('says a country verified already, the dialog staying open', async () => {
    const s = settingsServer();
    s.on('POST /v1/commands/outreach.verify_country', problem(409, 'outreach_country_verified'));
    const { user } = showSettings(s);
    await user.click(await screen.findByRole('button', { name: 'Verify a country' }));
    const dialog = await screen.findByRole('dialog', { name: 'Verify a country' });
    await chooseCountry(user, dialog, 'Country', 'France');
    await user.type(within(dialog).getByRole('textbox', { name: /^What you checked/ }), 'Again');
    await user.click(within(dialog).getByRole('button', { name: 'Verify' }));
    expect(await within(dialog).findByRole('alert')).toHaveTextContent('That country is verified already.');
  });

  it('adds a rule that only denies: what is ticked is sent, nothing ticked means every one', async () => {
    const { s, user } = showSettings();
    await user.click(await screen.findByRole('button', { name: 'Add rule' }));
    const dialog = await screen.findByRole('dialog', { name: 'Add a rule' });
    await user.type(within(dialog).getByRole('textbox', { name: /^Name/ }), 'no cold sms');
    await user.click(within(dialog).getByRole('button', { name: 'Add rule' }));
    expect(within(dialog).getByText('Use 1 to 64 letters, digits and hyphens.')).toBeInTheDocument();
    expect(s.to('POST /v1/commands/outreach.add_rule')).toHaveLength(0);
    await user.clear(within(dialog).getByRole('textbox', { name: /^Name/ }));
    await user.type(within(dialog).getByRole('textbox', { name: /^Name/ }), 'no-cold-sms-FR');
    await chooseCountry(user, dialog, 'Add a country', 'France');
    expect(within(dialog).getByRole('button', { name: 'Remove France' })).toBeInTheDocument();
    await user.click(within(dialog).getByRole('checkbox', { name: 'SMS' }));
    await user.click(within(dialog).getByRole('checkbox', { name: 'Cold' }));
    await user.type(within(dialog).getByRole('textbox', { name: /^Why/ }), 'Our lawyer said so.');
    await user.click(within(dialog).getByRole('button', { name: 'Add rule' }));
    expect(await screen.findByText('Rule no-cold-sms-FR added')).toBeInTheDocument();
    expect(s.to('POST /v1/commands/outreach.add_rule')[0]?.body).toEqual({
      key: 'no-cold-sms-FR',
      countries: ['FR'],
      channels: ['sms'],
      bases: ['cold'],
      explanation: 'Our lawyer said so.',
    });
  });

  it('sends a rule with nothing chosen as one for every country, channel and basis', async () => {
    const { s, user } = showSettings();
    await user.click(await screen.findByRole('button', { name: 'Add rule' }));
    const dialog = await screen.findByRole('dialog', { name: 'Add a rule' });
    await user.type(within(dialog).getByRole('textbox', { name: /^Name/ }), 'pause-all');
    await user.click(within(dialog).getByRole('button', { name: 'Add rule' }));
    await screen.findByText('Rule pause-all added');
    expect(s.to('POST /v1/commands/outreach.add_rule')[0]?.body).toEqual({ key: 'pause-all' });
  });

  it('says a rule name taken, the dialog staying open', async () => {
    const s = settingsServer();
    s.on('POST /v1/commands/outreach.add_rule', problem(409, 'outreach_rule_key_taken'));
    const { user } = showSettings(s);
    await user.click(await screen.findByRole('button', { name: 'Add rule' }));
    const dialog = await screen.findByRole('dialog', { name: 'Add a rule' });
    await user.type(within(dialog).getByRole('textbox', { name: /^Name/ }), 'DACH-cold-email');
    await user.click(within(dialog).getByRole('button', { name: 'Add rule' }));
    expect(await within(dialog).findByRole('alert')).toHaveTextContent(
      'Another rule has that name. Choose another.',
    );
  });

  it('says a rule removed in the meantime, the confirmation staying open', async () => {
    const s = settingsServer();
    s.on('POST /v1/commands/outreach.remove_rule', problem(404, 'outreach_rule_not_found'));
    const { user } = showSettings(s);
    await user.click(await screen.findByRole('button', { name: 'Actions for no-cold-sms-FR' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Remove rule' }));
    const confirm = await screen.findByRole('alertdialog', { name: 'Remove the rule no-cold-sms-FR?' });
    await user.click(within(confirm).getByRole('button', { name: 'Remove rule' }));
    expect(
      await within(confirm).findByText('That rule no longer exists. The list has been updated.'),
    ).toBeInTheDocument();
    expect(screen.getByRole('alertdialog', { name: 'Remove the rule no-cold-sms-FR?' })).toBeInTheDocument();
  });

  it('says a verification removed in the meantime, the confirmation staying open', async () => {
    const s = settingsServer();
    s.on('POST /v1/commands/outreach.unverify_country', problem(404, 'outreach_country_not_verified'));
    const { user } = showSettings(s);
    const table = await screen.findByRole('table', { name: 'Verified countries' });
    await within(table).findByText('France');
    await user.click(within(rowWith(table, 'France')).getByRole('button', { name: 'Actions for France' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Remove verification' }));
    const confirm = await screen.findByRole('alertdialog', { name: 'Remove the verification of France?' });
    await user.click(within(confirm).getByRole('button', { name: 'Remove verification' }));
    expect(
      await within(confirm).findByText("That country isn't verified any more. The list has been updated."),
    ).toBeInTheDocument();
    expect(
      screen.getByRole('alertdialog', { name: 'Remove the verification of France?' }),
    ).toBeInTheDocument();
  });

  it('refuses an explanation over 500 characters before sending anything', async () => {
    const { s, user } = showSettings();
    await user.click(await screen.findByRole('button', { name: 'Add rule' }));
    const dialog = await screen.findByRole('dialog', { name: 'Add a rule' });
    await user.type(within(dialog).getByRole('textbox', { name: /^Name/ }), 'long-one');
    await user.click(within(dialog).getByRole('textbox', { name: /^Why/ }));
    await user.paste('x'.repeat(501));
    await user.click(within(dialog).getByRole('button', { name: 'Add rule' }));
    expect(within(dialog).getByText('Keep it to 500 characters.')).toBeInTheDocument();
    expect(s.to('POST /v1/commands/outreach.add_rule')).toHaveLength(0);
  });

  it('is at the path the app links to (the Shell test finds it in the palette)', () => {
    expect(routes.map((r) => r.path)).toEqual([OUTREACH_PATH]);
  });
});

const EMAIL_DENIED: Eligibility = {
  businessLineId: LINE_A.id,
  countries: ['DE'],
  countrySource: 'record',
  standings: [{ basis: 'cold', status: 'prospect', from: 'none' }],
  channels: [
    {
      channel: 'email',
      outcome: 'denied',
      overridable: true,
      denials: [
        {
          rule: 'DACH-cold-email',
          jurisdiction: 'countries',
          country: 'DE',
          overridable: true,
          permanent: true,
          explanation: 'English text from the server',
          reason: 'denied: cold email to DE (rule DACH-cold-email)',
        },
      ],
    },
    { channel: 'phone', outcome: 'allowed', overridable: true, denials: [] },
    { channel: 'linkedin', outcome: 'allowed', overridable: true, denials: [] },
    { channel: 'sms', outcome: 'allowed', overridable: true, denials: [] },
  ],
};

const ANNA_PATH = `GET /v1/people/${ANNA_ID}`;

const refusal = (extra: Record<string, unknown> = {}) =>
  problem(403, 'outreach_denied', {
    detail: 'denied: cold email to DE (rule DACH-cold-email)',
    rule: 'DACH-cold-email',
    rules: ['DACH-cold-email'],
    reason: 'denied: cold email to DE (rule DACH-cold-email)',
    channel: 'email',
    country: 'DE',
    overridable: true,
    personId: ANNA_ID,
    ...extra,
  });

describe('eligibility', () => {
  it('shows a person’s chips per line and channel, the country and why a channel is denied', async () => {
    const s = contactServer({
      [ANNA_PATH]: json(200, { ...person({ country: 'DE' }), outreach: [EMAIL_DENIED] }),
    });
    show(<PersonDetail me={me()} id={ANNA_ID} />, s, `/people/${ANNA_ID}`);
    const panel = await screen.findByRole('region', { name: 'Outreach' });
    expect(within(panel).getByText('Email denied by DACH-cold-email')).toBeInTheDocument();
    expect(within(panel).getByText('Phone allowed')).toBeInTheDocument();
    expect(within(panel).getByText('SMS allowed')).toBeInTheDocument();
    expect(within(panel).getByText('Country: Germany')).toBeInTheDocument();
    expect(
      within(panel).getByText(
        'Germany, Austria and Switzerland restrict unsolicited commercial email, to businesses as well as consumers.',
      ),
    ).toBeInTheDocument();
    expect(await within(panel).findByText('Consulting')).toBeInTheDocument();
  });

  it('says where an organisation’s country came from, or that it is unknown', async () => {
    const s = contactServer({
      [`GET /v1/organisations/${ACME_ID}`]: json(200, {
        ...organisation(),
        outreach: [
          { ...EMAIL_DENIED, countries: ['CH'], countrySource: 'email_domain' },
          { ...EMAIL_DENIED, businessLineId: 'other', countries: [], countrySource: 'unknown' },
        ],
      }),
    });
    show(<OrganisationDetail me={me()} id={ACME_ID} />, s, `/organisations/${ACME_ID}`);
    const panel = await screen.findByRole('region', { name: 'Outreach' });
    expect(within(panel).getByText('Country from the email domain: Switzerland')).toBeInTheDocument();
    expect(within(panel).getByText('Country unknown, so treated as not verified')).toBeInTheDocument();
  });

  it('shows no panel for a deleted person', async () => {
    const s = contactServer({
      [ANNA_PATH]: json(200, { ...person({ deletedAt: '2026-12-12T10:00:00Z' }), outreach: [EMAIL_DENIED] }),
    });
    show(<PersonDetail me={me()} id={ANNA_ID} />, s, `/people/${ANNA_ID}`);
    await screen.findByRole('heading', { level: 1, name: 'Anna Berg' });
    expect(screen.queryByRole('region', { name: 'Outreach' })).not.toBeInTheDocument();
  });

  it('shows each list member’s chip on the list’s channel', async () => {
    const s = listServer({
      [`GET /v1/prospect-lists/${LIST_ID}/members`]: json(200, {
        members: [
          { ...ANNA_ON_LIST, outreach: EMAIL_DENIED.channels[0] },
          {
            ...BEN_ON_LIST,
            outreach: { channel: 'email', outcome: 'allowed', overridable: true, denials: [] },
          },
          ACME_ON_LIST,
        ],
      }),
    });
    show(<ListPage id={LIST_ID} />, s, `/lists/${LIST_ID}`);
    const anna = await screen.findByRole('row', { name: /Anna Berg/ });
    expect(within(anna).getByText('Email denied by DACH-cold-email')).toBeInTheDocument();
    expect(within(anna).getByText(/restrict unsolicited commercial email/)).toBeInTheDocument();
    expect(within(screen.getByRole('row', { name: /Ben/ })).getByText('Email allowed')).toBeInTheDocument();
  });
});

describe('the override of a refused outreach', () => {
  async function logEmail(s: FakeServer) {
    const { user } = show(<PersonDetail me={me()} id={ANNA_ID} />, s, `/people/${ANNA_ID}`);
    await screen.findByRole('heading', { level: 1, name: 'Anna Berg' });
    await user.click(screen.getByRole('button', { name: 'Log touch' }));
    const dialog = await screen.findByRole('dialog', { name: 'Log a touch with Anna Berg' });
    // The first line, under "All lines", once the lines are read.
    await waitFor(() => {
      expect(within(dialog).getByRole('combobox', { name: 'Business line' })).toHaveTextContent('Consulting');
    });
    await user.type(within(dialog).getByRole('textbox', { name: 'What was said or sent' }), 'Intro email');
    await user.click(within(dialog).getByRole('button', { name: 'Log touch' }));
    return { user, dialog };
  }

  it('says the rule and why, asks for a reason and logs anyway with it', async () => {
    let calls = 0;
    const s = listServer({
      [ANNA_PATH]: json(200, person({ country: 'DE' })),
      'POST /v1/commands/touch.log': (sent) => {
        calls += 1;
        return calls === 1 ? refusal() : json(200, { ...(sent.body as object), changes: [] });
      },
    });
    const { user, dialog } = await logEmail(s);
    const alert = await within(dialog).findByRole('alert');
    expect(alert).toHaveTextContent('Refused by the rule DACH-cold-email');
    expect(alert).toHaveTextContent('Germany, Austria and Switzerland restrict unsolicited commercial email');
    expect(alert).toHaveTextContent('Country: Germany');
    // The reason is required before anything is sent again.
    await user.click(within(dialog).getByRole('button', { name: 'Log anyway' }));
    expect(within(dialog).getByText("Say why you're reaching out anyway.")).toBeInTheDocument();
    expect(s.to('POST /v1/commands/touch.log')).toHaveLength(1);
    await user.type(
      within(dialog).getByRole('textbox', { name: /^Why reach out anyway/ }),
      'She asked us to write at the fair.',
    );
    await user.click(within(dialog).getByRole('button', { name: 'Log anyway' }));
    expect(await screen.findByText('Touch with Anna Berg logged')).toBeInTheDocument();
    expect(s.to('POST /v1/commands/touch.log')[1]?.body).toMatchObject({
      channel: 'email',
      personId: ANNA_ID,
      outreachOverride: { reason: 'She asked us to write at the fair.' },
    });
  });

  // Regression: a workspace rule's refusal said the server's English log text, in every language.
  it('explains a workspace rule by what the admin wrote, never the server’s reason', async () => {
    const reason = 'denied: cold email to DE (rule no-cold-sms-FR)';
    const s = listServer({
      [ANNA_PATH]: json(200, person({ country: 'DE' })),
      'GET /v1/outreach/rules': json(200, {
        ruleSet: { key: 'default', version: 1, description: '' },
        rules: RULES,
      }),
      'POST /v1/commands/touch.log': refusal({ rule: 'no-cold-sms-FR', rules: ['no-cold-sms-FR'], reason }),
    });
    const { dialog } = await logEmail(s);
    const alert = await within(dialog).findByRole('alert');
    expect(alert).toHaveTextContent('Refused by the rule no-cold-sms-FR');
    await waitFor(() => {
      expect(alert).toHaveTextContent('Our lawyer said so.');
    });
    expect(alert).not.toHaveTextContent(reason);
  });

  it('says a rule it cannot find has no explanation, never the server’s reason', async () => {
    const reason = 'denied: cold email to DE (rule gone-rule)';
    const s = listServer({
      [ANNA_PATH]: json(200, person({ country: 'DE' })),
      'GET /v1/outreach/rules': json(200, {
        ruleSet: { key: 'default', version: 1, description: '' },
        rules: RULES,
      }),
      'POST /v1/commands/touch.log': refusal({ rule: 'gone-rule', rules: ['gone-rule'], reason }),
    });
    const { dialog } = await logEmail(s);
    const alert = await within(dialog).findByRole('alert');
    expect(alert).toHaveTextContent('No explanation given.');
    expect(alert).not.toHaveTextContent(reason);
  });

  it('offers no override for do-not-contact and sends nothing more', async () => {
    const s = listServer({
      [ANNA_PATH]: json(200, person()),
      'POST /v1/commands/touch.log': refusal({
        rule: 'do-not-contact',
        rules: ['do-not-contact'],
        country: undefined,
        overridable: false,
        reason: 'denied: email to a contact marked do-not-contact (rule do-not-contact)',
      }),
    });
    const { user, dialog } = await logEmail(s);
    const alert = await within(dialog).findByRole('alert');
    expect(alert).toHaveTextContent('Refused by the rule do-not-contact');
    expect(alert).toHaveTextContent(
      'change their relationship’s status from Do not contact first'.replace('’', "'"),
    );
    expect(within(dialog).queryByRole('textbox', { name: /^Why reach out anyway/ })).not.toBeInTheDocument();
    expect(within(dialog).queryByRole('button', { name: 'Log anyway' })).not.toBeInTheDocument();
    await user.click(within(dialog).getByRole('button', { name: 'Log touch' }));
    expect(s.to('POST /v1/commands/touch.log')).toHaveLength(1);
  });

  it('forgets the refusal when the channel changes', async () => {
    const s = listServer({ [ANNA_PATH]: json(200, person()), 'POST /v1/commands/touch.log': refusal() });
    const { user, dialog } = await logEmail(s);
    await within(dialog).findByRole('alert');
    await user.click(within(dialog).getByRole('combobox', { name: 'Channel' }));
    await user.click(await screen.findByRole('option', { name: 'Phone' }));
    expect(within(dialog).queryByRole('alert')).not.toBeInTheDocument();
    expect(within(dialog).getByRole('button', { name: 'Log touch' })).toBeInTheDocument();
  });

  it('adds members anyway with a reason when the rules refuse one of them', async () => {
    let calls = 0;
    const s = listServer({
      [`GET /v1/people`]: json(200, { people: [person()] }),
      'POST /v1/commands/prospect_list.add_members': () => {
        calls += 1;
        return calls === 1 ? refusal() : json(200, { added: [ANNA_ON_LIST], alreadyMembers: 0 });
      },
    });
    const { user } = show(<ListPage id={LIST_ID} />, s, `/lists/${LIST_ID}`);
    await user.click(await screen.findByRole('button', { name: 'Add members' }));
    const dialog = await screen.findByRole('dialog', { name: 'Add to DACH manufacturers' });
    await user.click(within(dialog).getByRole('button', { name: /^Person/ }));
    await user.type(await screen.findByRole('searchbox', { name: 'Find a person' }), 'Anna');
    await user.click(await screen.findByRole('button', { name: /^Anna Berg$/ }));
    await user.click(within(dialog).getByRole('button', { name: /^Add 1/ }));
    expect(await within(dialog).findByRole('alert')).toHaveTextContent('Refused by the rule DACH-cold-email');
    await user.type(
      within(dialog).getByRole('textbox', { name: /^Why reach out anyway/ }),
      'Met at the fair.',
    );
    await user.click(within(dialog).getByRole('button', { name: 'Add anyway' }));
    await waitFor(() => {
      expect(s.to('POST /v1/commands/prospect_list.add_members')).toHaveLength(2);
    });
    expect(s.to('POST /v1/commands/prospect_list.add_members')[1]?.body).toMatchObject({
      personIds: [ANNA_ID],
      outreachOverride: { reason: 'Met at the fair.' },
    });
  });
});

describe('a refused batch of members', () => {
  const BEN = person({ id: BEN_ID, name: 'Ben Ott', emails: ['ben@acme.example'] });

  async function chooseBoth(s: FakeServer) {
    const { user } = show(<ListPage id={LIST_ID} />, s, `/lists/${LIST_ID}`);
    await user.click(await screen.findByRole('button', { name: 'Add members' }));
    const dialog = await screen.findByRole('dialog', { name: 'Add to DACH manufacturers' });
    for (const name of ['Anna Berg', 'Ben Ott']) {
      await user.click(within(dialog).getByRole('button', { name: /^Person/ }));
      await user.type(await screen.findByRole('searchbox', { name: 'Find a person' }), name.slice(0, 3));
      await user.click(await screen.findByRole('button', { name: new RegExp(`^${name}$`) }));
    }
    await user.click(within(dialog).getByRole('button', { name: /^Add 2/ }));
    return { user, dialog };
  }

  // R-3.14.4: the batch is refused naming the first target denied; the dialog names them among the
  // chosen and takes them off, so the rest can be added.
  it('names the member a do-not-contact refusal is for, and adds the rest once they are taken off', async () => {
    let calls = 0;
    const s = listServer({
      'GET /v1/people': json(200, { people: [person(), BEN] }),
      [`GET /v1/people/${BEN_ID}`]: json(200, BEN),
      'POST /v1/commands/prospect_list.add_members': () => {
        calls += 1;
        return calls === 1
          ? refusal({
              rule: 'do-not-contact',
              rules: ['do-not-contact'],
              overridable: false,
              personId: BEN_ID,
            })
          : json(200, { added: [ANNA_ON_LIST], alreadyMembers: 0 });
      },
    });
    const { user, dialog } = await chooseBoth(s);
    expect(await within(dialog).findByText(/The rules refused Ben Ott\./)).toBeInTheDocument();
    expect(within(dialog).queryByText(/covers|overrides the rules for all/)).not.toBeInTheDocument();
    const remove = within(dialog).getAllByRole('button', { name: "Don't add Ben Ott" });
    await user.click(present(remove.at(-1)));
    expect(within(dialog).queryByText(/The rules refused/)).not.toBeInTheDocument();
    await user.click(within(dialog).getByRole('button', { name: /^Add 1/ }));
    await waitFor(() => {
      expect(s.to('POST /v1/commands/prospect_list.add_members')).toHaveLength(2);
    });
    const second = s.to('POST /v1/commands/prospect_list.add_members')[1]?.body as Record<string, unknown>;
    expect(second['personIds']).toEqual([ANNA_ID]);
    expect(second).not.toHaveProperty('outreachOverride');
  });

  // Assumed (docs/assumptions/agents.md, web-inbound#2): one reason overrides the rules for every chosen
  // member, and the dialog says so before it is sent.
  it('says the override covers every chosen member', async () => {
    const s = listServer({
      'GET /v1/people': json(200, { people: [person(), BEN] }),
      [`GET /v1/people/${BEN_ID}`]: json(200, BEN),
      'POST /v1/commands/prospect_list.add_members': refusal({ personId: BEN_ID }),
    });
    const { dialog } = await chooseBoth(s);
    expect(await within(dialog).findByText(/The rules refused Ben Ott\./)).toBeInTheDocument();
    expect(
      within(dialog).getByText(
        'Adding anyway overrides the rules for all 2 chosen members, and your reason is recorded for each of them.',
      ),
    ).toBeInTheDocument();
  });
});

const DRAFT: Draft = {
  id: DRAFT_ID,
  businessLineId: LINE_A.id,
  channel: 'email',
  personId: ANNA_ID,
  subject: 'Your fair visit',
  body: 'Hello Anna,\nthanks for stopping by.',
  status: 'draft',
  createdAt: new Date(Date.now() - 3_600_000).toISOString(),
  createdBy: { kind: 'agent', id: 'agent-1' },
  version: 2,
};

describe('drafts', () => {
  function showAnna(routes: Parameters<typeof contactServer>[0] = {}) {
    const s = listServer({
      [ANNA_PATH]: json(200, person()),
      'GET /v1/outreach/drafts': json(200, { drafts: [DRAFT] }),
      'POST /v1/commands/outreach_draft.mark_sent': json(200, { draft: { ...DRAFT, status: 'sent' } }),
      'POST /v1/commands/outreach_draft.discard': json(200, { ...DRAFT, status: 'discarded' }),
      ...routes,
    });
    return { s, ...show(<PersonDetail me={me()} id={ANNA_ID} />, s, `/people/${ANNA_ID}`) };
  }

  it('shows an agent’s draft on the person’s page, with a mail link carrying it', async () => {
    const { s, user } = showAnna();
    const panel = await screen.findByRole('region', { name: 'Drafts to send' });
    expect(within(panel).getByText('Your fair visit')).toBeInTheDocument();
    expect(within(panel).getByText(/thanks for stopping by/)).toBeInTheDocument();
    expect(within(panel).getByText('Written by an agent')).toBeInTheDocument();
    expect(within(panel).getByRole('link', { name: 'Open in mail app' })).toHaveAttribute(
      'href',
      'mailto:anna@acme.example?subject=Your%20fair%20visit&body=Hello%20Anna%2C%0D%0Athanks%20for%20stopping%20by.',
    );
    const query = s.to('GET /v1/outreach/drafts')[0]?.query;
    expect(query?.get('person')).toBe(ANNA_ID);
    expect(query?.get('status')).toBe('draft');
    await user.click(within(panel).getByRole('button', { name: 'Copy' }));
    expect(await screen.findByText('Draft copied')).toBeInTheDocument();
    expect(await navigator.clipboard.readText()).toBe(draftText(DRAFT));
  });

  it('says when the browser refuses to copy a draft', async () => {
    const { user } = showAnna();
    const panel = await screen.findByRole('region', { name: 'Drafts to send' });
    vi.spyOn(navigator.clipboard, 'writeText').mockRejectedValue(
      new DOMException('denied', 'NotAllowedError'),
    );
    await user.click(within(panel).getByRole('button', { name: 'Copy' }));
    expect(
      await screen.findByText("Your browser didn't allow copying. Select the text and copy it yourself."),
    ).toBeInTheDocument();
    expect(screen.queryByText('Draft copied')).not.toBeInTheDocument();
    vi.restoreAllMocks();
  });

  it('names a member who wrote a draft, and never calls a person’s draft an agent’s', async () => {
    const mine = {
      ...DRAFT,
      id: `${DRAFT_ID.slice(0, -1)}2`,
      subject: 'By Olive',
      createdBy: { kind: 'user' as const, id: 'user-olive' },
    };
    const gone = {
      ...DRAFT,
      id: `${DRAFT_ID.slice(0, -1)}3`,
      subject: 'By someone gone',
      createdBy: { kind: 'user' as const, id: 'user-gone' },
    };
    showAnna({ 'GET /v1/outreach/drafts': json(200, { drafts: [mine, gone] }) });
    const panel = await screen.findByRole('region', { name: 'Drafts to send' });
    expect(await within(panel).findByText('Written by Olive')).toBeInTheDocument();
    expect(within(panel).getByText('A former member')).toBeInTheDocument();
    expect(within(panel).queryByText('Written by an agent')).not.toBeInTheDocument();
  });

  it('marks a draft sent with what it was read as, and its version', async () => {
    const { s, user } = showAnna();
    const panel = await screen.findByRole('region', { name: 'Drafts to send' });
    await user.click(within(panel).getByRole('button', { name: 'Mark sent' }));
    const dialog = await screen.findByRole('dialog', { name: 'Mark the draft sent?' });
    await user.click(within(dialog).getByRole('button', { name: 'Mark sent' }));
    expect(await screen.findByText('Draft marked sent and logged as a touch')).toBeInTheDocument();
    const sent = s.to('POST /v1/commands/outreach_draft.mark_sent')[0];
    expect(sent?.body).toEqual({
      draftId: DRAFT_ID,
      businessLineId: LINE_A.id,
      channel: 'email',
      personId: ANNA_ID,
    });
    expect(sent?.headers.get('If-Match')).toBe('"2"');
  });

  // The server no longer lists a sent draft, so the panel goes with it once it is marked sent; the toast
  // still says so (in the browser that toast was lost: web/e2e/outreach.spec.ts is its regression).
  it('says the draft was sent although the refetch drops it', async () => {
    let sent = false;
    const { user } = showAnna({
      'GET /v1/outreach/drafts': () => json(200, { drafts: sent ? [] : [DRAFT] }),
      'POST /v1/commands/outreach_draft.mark_sent': () => {
        sent = true;
        return json(200, { draft: { ...DRAFT, status: 'sent' } });
      },
    });
    const panel = await screen.findByRole('region', { name: 'Drafts to send' });
    await user.click(within(panel).getByRole('button', { name: 'Mark sent' }));
    const dialog = await screen.findByRole('dialog', { name: 'Mark the draft sent?' });
    await user.click(within(dialog).getByRole('button', { name: 'Mark sent' }));
    expect(await screen.findByText('Draft marked sent and logged as a touch')).toBeInTheDocument();
    await waitFor(() => {
      expect(screen.queryByRole('region', { name: 'Drafts to send' })).not.toBeInTheDocument();
    });
  });

  it('marks a refused draft sent anyway, with a reason', async () => {
    let calls = 0;
    const { s, user } = showAnna({
      'POST /v1/commands/outreach_draft.mark_sent': () => {
        calls += 1;
        return calls === 1 ? refusal() : json(200, { draft: { ...DRAFT, status: 'sent' } });
      },
    });
    const panel = await screen.findByRole('region', { name: 'Drafts to send' });
    await user.click(within(panel).getByRole('button', { name: 'Mark sent' }));
    const dialog = await screen.findByRole('dialog', { name: 'Mark the draft sent?' });
    await user.click(within(dialog).getByRole('button', { name: 'Mark sent' }));
    await within(dialog).findByRole('alert');
    await user.type(
      within(dialog).getByRole('textbox', { name: /^Why reach out anyway/ }),
      'She replied by phone.',
    );
    await user.click(within(dialog).getByRole('button', { name: 'Mark sent anyway' }));
    await screen.findByText('Draft marked sent and logged as a touch');
    expect(s.to('POST /v1/commands/outreach_draft.mark_sent')[1]?.body).toMatchObject({
      outreachOverride: { reason: 'She replied by phone.' },
    });
  });

  it('discards a draft after asking, with its version', async () => {
    const { s, user } = showAnna();
    const panel = await screen.findByRole('region', { name: 'Drafts to send' });
    await user.click(within(panel).getByRole('button', { name: 'Discard' }));
    const confirm = await screen.findByRole('alertdialog', { name: 'Discard the draft?' });
    await user.click(within(confirm).getByRole('button', { name: 'Discard' }));
    expect(await screen.findByText('Draft discarded')).toBeInTheDocument();
    const sent = s.to('POST /v1/commands/outreach_draft.discard')[0];
    expect(sent?.body).toEqual({ draftId: DRAFT_ID });
    expect(sent?.headers.get('If-Match')).toBe('"2"');
  });

  it('says a draft sent in the meantime', async () => {
    const { user } = showAnna({
      'POST /v1/commands/outreach_draft.discard': problem(409, 'outreach_draft_sent'),
    });
    const panel = await screen.findByRole('region', { name: 'Drafts to send' });
    await user.click(within(panel).getByRole('button', { name: 'Discard' }));
    const confirm = await screen.findByRole('alertdialog', { name: 'Discard the draft?' });
    await user.click(within(confirm).getByRole('button', { name: 'Discard' }));
    expect(await within(confirm).findByRole('alert')).toHaveTextContent(
      'That draft has been marked sent already.',
    );
  });

  it('shows a list’s drafts on its page, a phone draft without a mail link', async () => {
    const s = listServer({
      'GET /v1/outreach/drafts': json(200, {
        drafts: [{ ...DRAFT, channel: 'phone', subject: '', listId: LIST_ID }],
      }),
    });
    show(<ListPage id={LIST_ID} />, s, `/lists/${LIST_ID}`);
    const panel = await screen.findByRole('region', { name: 'Drafts to send' });
    expect(within(panel).getByText('No subject')).toBeInTheDocument();
    expect(within(panel).queryByRole('link', { name: 'Open in mail app' })).not.toBeInTheDocument();
    expect(s.to('GET /v1/outreach/drafts')[0]?.query.get('list')).toBe(LIST_ID);
  });

  it('shows no drafts panel when there are none', async () => {
    const s = listServer({ [ANNA_PATH]: json(200, person()) });
    show(<PersonDetail me={me()} id={ANNA_ID} />, s, `/people/${ANNA_ID}`);
    await screen.findByRole('heading', { level: 1, name: 'Anna Berg' });
    await waitFor(() => {
      expect(s.to('GET /v1/outreach/drafts')).toHaveLength(1);
    });
    expect(screen.queryByRole('region', { name: 'Drafts to send' })).not.toBeInTheDocument();
  });
});

describe('denialOf', () => {
  it('reads the refusal of the outreach rules', () => {
    const d = denialOf(403, {
      code: 'outreach_denied',
      rule: 'DACH-cold-email',
      rules: ['DACH-cold-email', 'unverified-cold-email'],
      reason: 'denied: cold email to DE (rule DACH-cold-email)',
      channel: 'email',
      country: 'DE',
      overridable: true,
      traceId: 't-1',
    });
    expect(d).toBeInstanceOf(OutreachDenied);
    expect(d).toMatchObject({
      status: 403,
      code: 'outreach_denied',
      rule: 'DACH-cold-email',
      rules: ['DACH-cold-email', 'unverified-cold-email'],
      channel: 'email',
      country: 'DE',
      overridable: true,
      traceId: 't-1',
    });
  });

  it('reads the target a refused batch names, a person or an organisation (R-3.14.4)', () => {
    expect(denialOf(403, { code: 'outreach_denied', rule: 'x', personId: ANNA_ID })).toMatchObject({
      personId: ANNA_ID,
      organisationId: undefined,
    });
    expect(denialOf(403, { code: 'outreach_denied', rule: 'x', organisationId: ACME_ID })).toMatchObject({
      personId: undefined,
      organisationId: ACME_ID,
    });
    expect(denialOf(403, { code: 'outreach_denied', rule: 'x', personId: 7 })?.personId).toBeUndefined();
  });

  it('is undefined for any other problem, and never throws', () => {
    fc.assert(
      fc.property(fc.integer({ min: 400, max: 599 }), fc.jsonValue(), (status, body) => {
        const d = denialOf(status, body);
        const isDenial =
          typeof body === 'object' &&
          body !== null &&
          !Array.isArray(body) &&
          body['code'] === 'outreach_denied';
        expect(d !== undefined).toBe(isDenial);
      }),
    );
  });

  it('lets a refusal be overridden only when the body says so, as true', () => {
    fc.assert(
      fc.property(fc.jsonValue(), fc.dictionary(fc.string(), fc.jsonValue()), (overridable, rest) => {
        const d = denialOf(403, { ...rest, code: 'outreach_denied', overridable });
        expect(d?.overridable).toBe(overridable === true);
        expect(d?.rules.every((r) => typeof r === 'string')).toBe(true);
      }),
    );
  });
});

describe('the checks the server makes', () => {
  it('refuses an override reason exactly where the server does: blank, or over 1,000 characters', () => {
    fc.assert(
      fc.property(fc.string({ unit: 'grapheme', maxLength: 1100 }), (reason) => {
        const chars = Array.from(reason).length;
        const want = reason.trim() === '' ? 'required' : chars > 1000 ? 'tooLong' : undefined;
        expect(overrideProblem(reason)).toBe(want);
      }),
    );
    expect(overrideProblem('😀'.repeat(1000))).toBeUndefined();
    expect(overrideProblem('😀'.repeat(1001))).toBe('tooLong');
  });

  it('trims a note before counting it', () => {
    expect(noteProblem('   ')).toBe('required');
    expect(noteProblem(` ${'a'.repeat(1000)} `)).toBeUndefined();
    expect(noteProblem('a'.repeat(1001))).toBe('tooLong');
  });

  it('takes a rule key of 1 to 64 letters, digits and hyphens', () => {
    fc.assert(
      fc.property(fc.string({ maxLength: 80 }), (key) => {
        expect(validKey(key)).toBe(/^[A-Za-z0-9-]{1,64}$/.test(key));
      }),
    );
  });
});

describe('mailtoHref', () => {
  it('carries the subject and body exactly, whatever they hold', () => {
    fc.assert(
      fc.property(fc.string({ unit: 'grapheme' }), fc.string({ unit: 'grapheme' }), (subject, body) => {
        const href = mailtoHref({ to: 'a@example.com', subject, body });
        const url = new URL(href);
        expect(url.protocol).toBe('mailto:');
        expect(url.pathname).toBe('a@example.com');
        // Nothing in the values breaks the link apart.
        expect(href.slice('mailto:'.length)).not.toMatch(/[\s#]/);
        const params = new Map(
          url.search
            .slice(1)
            .split('&')
            .filter((p) => p !== '')
            .map((p) => {
              const [k = '', v = ''] = p.split('=');
              return [k, decodeURIComponent(v)] as const;
            }),
        );
        const crlf = (s: string) => s.replace(/\r\n|\r|\n/g, '\r\n');
        expect(params.get('subject') ?? '').toBe(crlf(subject));
        expect(params.get('body') ?? '').toBe(crlf(body));
      }),
    );
  });

  it('leaves the address out when it is not known', () => {
    expect(mailtoHref({ subject: 'Hi', body: '' })).toBe('mailto:?subject=Hi');
  });
});
