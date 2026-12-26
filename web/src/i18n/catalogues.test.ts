// R-5.2.2: the catalogues of the 12 locales (docs/SPEC.md §5.2) stay in step with en-US: the same keys, the
// same ICU placeholders, every message parses, nothing left in English by accident, and de-CH writes
// "ss", never "ß" (CLAUDE.md "Translations are written for the market").
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

import { parse, TYPE, type MessageFormatElement } from '@formatjs/icu-messageformat-parser';

import { NAMESPACES, resources } from '.';
import { DEFAULT_LOCALE, LOCALES } from './locales';

/** A catalogue as key path → message. */
function flatten(catalogue: unknown, prefix = ''): Map<string, string> {
  const out = new Map<string, string>();
  if (typeof catalogue !== 'object' || catalogue === null) return out;
  for (const [key, value] of Object.entries(catalogue)) {
    const path = prefix === '' ? key : `${prefix}.${key}`;
    if (typeof value === 'string') out.set(path, value);
    else for (const [k, v] of flatten(value, path)) out.set(k, v);
  }
  return out;
}

/** The names of a message's arguments, with their ICU types ("count:plural", "name:argument"). */
function placeholders(elements: MessageFormatElement[], into = new Set<string>()): Set<string> {
  for (const el of elements) {
    switch (el.type) {
      case TYPE.argument:
        into.add(`${el.value}:argument`);
        break;
      case TYPE.number:
      case TYPE.date:
      case TYPE.time:
        into.add(`${el.value}:${TYPE[el.type]}`);
        break;
      case TYPE.plural:
      case TYPE.select:
        into.add(`${el.value}:${TYPE[el.type]}`);
        for (const option of Object.values(el.options)) placeholders(option.value, into);
        break;
      case TYPE.tag:
        into.add(`<${el.value}>`);
        placeholders(el.children, into);
        break;
      default:
        break;
    }
  }
  return into;
}

const english = (ns: string) => flatten(resources[DEFAULT_LOCALE]?.[ns]);

/** Messages that are the same in a language as in English on purpose, with the reason. */
const sameAsEnglish: Record<string, string> = {
  'de-DE/connect:client': 'the word is "App" in this language too',
  'de-CH/connect:client': 'the word is "App" in this language too',
  'es/connect:client': 'the word is "App" in this language too',
  'it/connect:client': 'the word is "App" in this language too',
  'sv/connect:client': 'the word is "App" in this language too',
  'nb/connect:client': 'the word is "App" in this language too',
  'nl/connect:client': 'the word is "App" in this language too',
  'da/connect:client': 'the word is "App" in this language too',
  'common:appName': "the product's name",
  'common:timeline.actor.system': "the product's name",
  'common:timeline.audit.who.system': "the product's name",
  'it/auth:login.password': 'Italian says "password"',
  'it/auth:invite.password': 'Italian says "password"',
  'de-DE/shell:settings.fields.option': 'German says "Option", as the button and heading beside it do',
  'de-CH/shell:settings.fields.option': 'German says "Option", as the button and heading beside it do',
  'fr/shell:settings.fields.option': 'French says "Option", as the button beside it does',
  'fr/shell:settings.fields.options': 'French says "Options", as the button and rows below it do',
  'de-DE/common:timeline.fields.name': 'German says "Name", as the contact forms beside it do',
  'de-CH/common:timeline.fields.name': 'German says "Name", as the contact forms beside it do',
  'fr/common:timeline.composer.note': 'French says "note", as the history and the merge dialog do',
  'fr/common:timeline.composer.noteLabel': 'French says "note", as the history and the merge dialog do',
  'common:timeline.change.entry': 'placeholders and signs only; French spaces the colon',
  'shell:contacts.lineStatus': 'placeholders and signs only; French spaces the colon',
  'nl/common:timeline.fields.motion.productId': 'Dutch says "Product", as the settings do ("Producten")',
  'de-DE/deals:board.viewBoard': 'German product UIs say "Board" for a kanban board',
  'de-CH/deals:board.viewBoard': 'German product UIs say "Board" for a kanban board',
  'de-DE/deals:board.pipeline': 'German says "Pipeline", as the settings do ("Neue Pipeline")',
  'de-CH/deals:board.pipeline': 'German says "Pipeline", as the settings do ("Neue Pipeline")',
  'fr/deals:board.pipeline': 'French says "pipeline", as the settings do ("Pipelines de vente")',
  'it/deals:board.pipeline': 'Italian says "pipeline", as the settings do ("Pipeline di vendita")',
  'de-DE/deals:page.details': 'German says "Details"',
  'de-CH/deals:page.details': 'German says "Details"',
  'de-DE/common:timeline.actor.integrationBadge': 'German says "Integration"',
  'de-CH/common:timeline.actor.integrationBadge': 'German says "Integration"',
  'sv/common:timeline.actor.integrationBadge': 'Swedish says "integration"',
  'da/common:timeline.actor.integrationBadge': 'Danish says "integration"',
  'nl/deals:board.filters': 'Dutch says "Filters", as the contact lists do',
  'de-DE/deals:list.status': 'the word is "Status" in this language too',
  'de-DE/deals:list.statusFilter': 'the word is "Status" in this language too',
  'de-CH/deals:list.status': 'the word is "Status" in this language too',
  'de-CH/deals:list.statusFilter': 'the word is "Status" in this language too',
  'sv/deals:list.status': 'the word is "Status" in this language too',
  'sv/deals:list.statusFilter': 'the word is "Status" in this language too',
  'nb/deals:list.status': 'the word is "Status" in this language too',
  'nb/deals:list.statusFilter': 'the word is "Status" in this language too',
  'nl/deals:list.status': 'the word is "Status" in this language too',
  'nl/deals:list.statusFilter': 'the word is "Status" in this language too',
  'da/deals:list.status': 'the word is "Status" in this language too',
  'da/deals:list.statusFilter': 'the word is "Status" in this language too',
  'de-DE/deals:people.person': 'the word is "Person" in this language too',
  'de-CH/deals:people.person': 'the word is "Person" in this language too',
  'sv/deals:people.person': 'the word is "Person" in this language too',
  'nb/deals:people.person': 'the word is "Person" in this language too',
  'da/deals:people.person': 'the word is "Person" in this language too',
  'search:palette.closedDeal': 'placeholders and signs only',
  'common:ui.charts.value': 'placeholders and signs only; French spaces the colon',
  'common:ui.charts.item': 'placeholders and signs only; French spaces the colon',
  'search:quickAdd.pipeline.option': 'placeholders and signs only',
  'de-DE/search:quickAdd.pipeline.label': 'German says "Pipeline", as the settings do ("Neue Pipeline")',
  'de-CH/search:quickAdd.pipeline.label': 'German says "Pipeline", as the settings do ("Neue Pipeline")',
  'fr/search:quickAdd.pipeline.label': 'French says "pipeline", as the settings do ("Pipelines de vente")',
  'it/search:quickAdd.pipeline.label': 'Italian says "pipeline", as the settings do ("Pipeline di vendita")',
  'de-DE/search:quickAdd.activityDialog.person': 'the word is "Person" in this language too',
  'de-CH/search:quickAdd.activityDialog.person': 'the word is "Person" in this language too',
  'sv/search:quickAdd.activityDialog.person': 'the word is "Person" in this language too',
  'nb/search:quickAdd.activityDialog.person': 'the word is "Person" in this language too',
  'da/search:quickAdd.activityDialog.person': 'the word is "Person" in this language too',
  'de-DE/shell:nav.leads': 'the word is "Leads" in this language too',
  'de-DE/leads:page.title': 'the word is "Leads" in this language too',
  'de-CH/shell:nav.leads': 'the word is "Leads" in this language too',
  'de-CH/leads:page.title': 'the word is "Leads" in this language too',
  'es/shell:nav.leads': 'the word is "Leads" in this language too',
  'es/leads:page.title': 'the word is "Leads" in this language too',
  'nl/shell:nav.leads': 'the word is "Leads" in this language too',
  'nl/leads:page.title': 'the word is "Leads" in this language too',
  'sv/shell:nav.leads': 'the word is "Leads" in this language too',
  'sv/leads:page.title': 'the word is "Leads" in this language too',
  'nb/shell:nav.leads': 'the word is "Leads" in this language too',
  'nb/leads:page.title': 'the word is "Leads" in this language too',
  'da/shell:nav.leads': 'the word is "Leads" in this language too',
  'da/leads:page.title': 'the word is "Leads" in this language too',
  'de-DE/leads:columns.lead': 'the word is "Lead" in this language too',
  'de-CH/leads:columns.lead': 'the word is "Lead" in this language too',
  'es/leads:columns.lead': 'the word is "Lead" in this language too',
  'it/leads:columns.lead': 'the word is "Lead" in this language too',
  'nl/leads:columns.lead': 'the word is "Lead" in this language too',
  'sv/leads:columns.lead': 'the word is "Lead" in this language too',
  'nb/leads:columns.lead': 'the word is "Lead" in this language too',
  'da/leads:columns.lead': 'the word is "Lead" in this language too',
  'es/leads:reason.spam': 'the word is "Spam" in this language too, for a form or a sign-up as for mail',
  'it/leads:reason.spam': 'the word is "Spam" in this language too, for a form or a sign-up as for mail',
  'sv/leads:reason.spam': 'the word is "Spam" in this language too, for a form or a sign-up as for mail',
  'nb/leads:reason.spam': 'the word is "Spam" in this language too, for a form or a sign-up as for mail',
  'da/leads:reason.spam': 'the word is "Spam" in this language too, for a form or a sign-up as for mail',
  'leads:pql.badge': 'the abbreviation and the number only',
  'de-DE/leads:columns.status': 'the word is "Status" in this language too',
  'de-DE/leads:drawer.status': 'the word is "Status" in this language too',
  'de-CH/leads:columns.status': 'the word is "Status" in this language too',
  'de-CH/leads:drawer.status': 'the word is "Status" in this language too',
  'sv/leads:columns.status': 'the word is "Status" in this language too',
  'sv/leads:drawer.status': 'the word is "Status" in this language too',
  'nb/leads:columns.status': 'the word is "Status" in this language too',
  'nb/leads:drawer.status': 'the word is "Status" in this language too',
  'nl/leads:columns.status': 'the word is "Status" in this language too',
  'nl/leads:drawer.status': 'the word is "Status" in this language too',
  'integrations:tokens.hint': "the token's last characters only",
  'de-DE/integrations:tokens.columns.token': 'the word is "Token" in this language too',
  'de-DE/integrations:shown.token': 'the word is "Token" in this language too',
  'de-CH/integrations:tokens.columns.token': 'the word is "Token" in this language too',
  'de-CH/integrations:shown.token': 'the word is "Token" in this language too',
  'es/integrations:tokens.columns.token': 'the word is "Token" in this language too',
  'es/integrations:shown.token': 'the word is "Token" in this language too',
  'it/integrations:tokens.columns.token': 'the word is "Token" in this language too',
  'it/integrations:shown.token': 'the word is "Token" in this language too',
  'sv/integrations:tokens.columns.token': 'the word is "Token" in this language too',
  'sv/integrations:shown.token': 'the word is "Token" in this language too',
  'nb/integrations:tokens.columns.token': 'the word is "Token" in this language too',
  'nb/integrations:shown.token': 'the word is "Token" in this language too',
  'nl/integrations:tokens.columns.token': 'the word is "Token" in this language too',
  'nl/integrations:shown.token': 'the word is "Token" in this language too',
  'da/integrations:tokens.columns.token': 'the word is "Token" in this language too',
  'da/integrations:shown.token': 'the word is "Token" in this language too',
  'de-DE/integrations:tokens.columns.state': 'the word is "Status" in this language too',
  'de-CH/integrations:tokens.columns.state': 'the word is "Status" in this language too',
  'sv/integrations:tokens.columns.state': 'the word is "Status" in this language too',
  'nb/integrations:tokens.columns.state': 'the word is "Status" in this language too',
  'nl/integrations:tokens.columns.state': 'the word is "Status" in this language too',
  'da/integrations:tokens.columns.state': 'the word is "Status" in this language too',
  'da/leads:columns.status': 'the word is "Status" in this language too',
  'da/leads:drawer.status': 'the word is "Status" in this language too',
  'fr/leads:attribution.pageUrl': 'French says "page"',
  'nl/leads:source.ingest': 'Dutch says "Product", as the settings do ("Producten")',
  'nl/leads:columns.score': 'Dutch says "score"',
  'nl/leads:score.label': 'Dutch says "score"',
  'lists:channel.linkedin': 'a brand name, the same in every language',
  'de-DE/lists:channel.sms': 'the word is "SMS" in this language too',
  'de-CH/lists:channel.sms': 'the word is "SMS" in this language too',
  'fr/lists:channel.sms': 'the word is "SMS" in this language too',
  'es/lists:channel.sms': 'the word is "SMS" in this language too',
  'it/lists:channel.sms': 'the word is "SMS" in this language too',
  'nb/lists:channel.sms': 'the word is "SMS" in this language too',
  'da/lists:channel.sms': 'the word is "SMS" in this language too',
  'de-DE/lists:new.name': 'German says "Name", as the contact forms beside it do',
  'de-DE/lists:members.name': 'German says "Name", as the contact forms beside it do',
  'de-CH/lists:new.name': 'German says "Name", as the contact forms beside it do',
  'de-CH/lists:members.name': 'German says "Name", as the contact forms beside it do',
  'de-DE/lists:kind.person': 'the word is "Person" in this language too',
  'de-DE/lists:add.person': 'the word is "Person" in this language too',
  'de-CH/lists:kind.person': 'the word is "Person" in this language too',
  'de-CH/lists:add.person': 'the word is "Person" in this language too',
  'sv/lists:kind.person': 'the word is "Person" in this language too',
  'sv/lists:add.person': 'the word is "Person" in this language too',
  'nb/lists:kind.person': 'the word is "Person" in this language too',
  'nb/lists:add.person': 'the word is "Person" in this language too',
  'da/lists:kind.person': 'the word is "Person" in this language too',
  'da/lists:add.person': 'the word is "Person" in this language too',
  'de-DE/lists:members.status': 'the word is "Status" in this language too',
  'de-CH/lists:members.status': 'the word is "Status" in this language too',
  'sv/lists:members.status': 'the word is "Status" in this language too',
  'nb/lists:members.status': 'the word is "Status" in this language too',
  'nl/lists:members.status': 'the word is "Status" in this language too',
  'da/lists:members.status': 'the word is "Status" in this language too',
  'fr/lists:members.kind': 'the word is "Type" in this language too',
  'nb/lists:members.kind': 'the word is "Type" in this language too',
  'nl/lists:members.kind': 'the word is "Type" in this language too',
  'da/lists:members.kind': 'the word is "Type" in this language too',
  'fr/lists:columns.total': 'the word is "Total" in this language too',
  'es/lists:columns.total': 'the word is "Total" in this language too',
  'import:errorsTable.withField': 'placeholders and signs only',
  'import:target.custom': 'placeholders and signs only',
  'import:target.field': 'placeholders and signs only',
  'import:upload.chosen': 'placeholders and signs only',
  'integrations:products.option': 'placeholders and signs only',
  'integrations:rules.summary.event': 'the event type label only',
  'de-DE/import:entity.lead': 'the word is "Lead" in this language too',
  'de-CH/import:entity.lead': 'the word is "Lead" in this language too',
  'es/import:entity.lead': 'the word is "Lead" in this language too',
  'it/import:entity.lead': 'the word is "Lead" in this language too',
  'sv/import:entity.lead': 'the word is "Lead" in this language too',
  'nb/import:entity.lead': 'the word is "Lead" in this language too',
  'nl/import:entity.lead': 'the word is "Lead" in this language too',
  'da/import:entity.lead': 'the word is "Lead" in this language too',
  'de-DE/import:kind.leads': 'the word is "Leads" in this language too',
  'de-CH/import:kind.leads': 'the word is "Leads" in this language too',
  'es/import:kind.leads': 'the word is "Leads" in this language too',
  'sv/import:kind.leads': 'the word is "Leads" in this language too',
  'nb/import:kind.leads': 'the word is "Leads" in this language too',
  'nl/import:kind.leads': 'the word is "Leads" in this language too',
  'da/import:kind.leads': 'the word is "Leads" in this language too',
  'de-DE/import:entity.person': 'the word is "Person" in this language too',
  'de-CH/import:entity.person': 'the word is "Person" in this language too',
  'sv/import:entity.person': 'the word is "Person" in this language too',
  'nb/import:entity.person': 'the word is "Person" in this language too',
  'da/import:entity.person': 'the word is "Person" in this language too',
  'de-DE/import:errorsTable.problem': 'the word is "Problem" in this language too',
  'de-CH/import:errorsTable.problem': 'the word is "Problem" in this language too',
  'sv/import:errorsTable.problem': 'the word is "Problem" in this language too',
  'nb/import:errorsTable.problem': 'the word is "Problem" in this language too',
  'da/import:errorsTable.problem': 'the word is "Problem" in this language too',
  'nl/import:field.lead.score': 'the word is "Score" in this language too',
  'de-DE/import:field.organisation.domain': 'the word is "Domain" in this language too',
  'de-CH/import:field.organisation.domain': 'the word is "Domain" in this language too',
  'de-DE/import:field.organisation.name': 'the word is "Name" in this language too',
  'de-CH/import:field.organisation.name': 'the word is "Name" in this language too',
  'de-DE/import:field.person.name': 'the word is "Name" in this language too',
  'de-CH/import:field.person.name': 'the word is "Name" in this language too',
  'de-DE/import:field.relationship.status': 'the word is "Status" in this language too',
  'de-CH/import:field.relationship.status': 'the word is "Status" in this language too',
  'sv/import:field.relationship.status': 'the word is "Status" in this language too',
  'nb/import:field.relationship.status': 'the word is "Status" in this language too',
  'nl/import:field.relationship.status': 'the word is "Status" in this language too',
  'da/import:field.relationship.status': 'the word is "Status" in this language too',
  'it/import:steps.file': 'the word is "File" in this language too',
  'fr/integrations:keys.columns.secret': 'the word is "Secret" in this language too',
  'fr/integrations:keys.shown.secret': 'the word is "Secret" in this language too',
  'fr/integrations:keys.state.active': 'the word is "Active" in this language too',
  'fr/integrations:rules.active': 'the word is "Active" in this language too',
  'fr/integrations:rules.columns.conditions': 'the word is "Conditions" in this language too',
  'fr/integrations:rules.form.condition': 'the word is "Condition" in this language too',
  'de-DE/integrations:keys.columns.state': 'the word is "Status" in this language too',
  'de-CH/integrations:keys.columns.state': 'the word is "Status" in this language too',
  'sv/integrations:keys.columns.state': 'the word is "Status" in this language too',
  'nb/integrations:keys.columns.state': 'the word is "Status" in this language too',
  'nl/integrations:keys.columns.state': 'the word is "Status" in this language too',
  'da/integrations:keys.columns.state': 'the word is "Status" in this language too',
  'de-DE/integrations:rules.columns.state': 'the word is "Status" in this language too',
  'de-CH/integrations:rules.columns.state': 'the word is "Status" in this language too',
  'sv/integrations:rules.columns.state': 'the word is "Status" in this language too',
  'nb/integrations:rules.columns.state': 'the word is "Status" in this language too',
  'nl/integrations:rules.columns.state': 'the word is "Status" in this language too',
  'da/integrations:rules.columns.state': 'the word is "Status" in this language too',
  'nl/integrations:products.product': 'the word is "Product" in this language too',
  'nl/integrations:rules.columns.score': 'the word is "Score" in this language too',
  'nl/integrations:rules.form.score': 'the word is "Score" in this language too',
  'agents:tokens.hint': "the token's last characters only",
  'approvals:detail.decided': 'placeholders and signs only',
  'approvals:record.named': 'placeholders and signs only; French spaces the colon',
  'today:proposals.meta': 'placeholders and signs only',
  'today:insights.meta': 'placeholders and signs only',
  'shell:nav.manyPending': 'the number and a plus sign only',
  'agents:list.atLeast': 'the number and a plus sign only',
  'de-DE/agents:clients.columns.client': 'the word is "App" in this language too',
  'de-DE/agents:shown.token': 'the word is "Token" in this language too',
  'de-DE/agents:tokens.columns.token': 'the word is "Token" in this language too',
  'de-CH/agents:clients.columns.client': 'the word is "App" in this language too',
  'de-CH/agents:shown.token': 'the word is "Token" in this language too',
  'de-CH/agents:tokens.columns.token': 'the word is "Token" in this language too',
  'es/agents:clients.columns.client': 'the word is "App" in this language too',
  'es/agents:shown.token': 'the word is "Token" in this language too',
  'es/agents:tokens.columns.token': 'the word is "Token" in this language too',
  'it/agents:clients.columns.client': 'the word is "App" in this language too',
  'it/agents:shown.token': 'the word is "Token" in this language too',
  'it/agents:tokens.columns.token': 'the word is "Token" in this language too',
  'sv/agents:clients.columns.client': 'the word is "App" in this language too',
  'sv/agents:shown.token': 'the word is "Token" in this language too',
  'sv/agents:tokens.columns.token': 'the word is "Token" in this language too',
  'nb/agents:clients.columns.client': 'the word is "App" in this language too',
  'nb/agents:shown.token': 'the word is "Token" in this language too',
  'nb/agents:tokens.columns.token': 'the word is "Token" in this language too',
  'nl/agents:clients.columns.client': 'the word is "App" in this language too',
  'nl/agents:shown.token': 'the word is "Token" in this language too',
  'nl/agents:tokens.columns.token': 'the word is "Token" in this language too',
  'da/agents:clients.columns.client': 'the word is "App" in this language too',
  'da/agents:shown.token': 'the word is "Token" in this language too',
  'da/agents:tokens.columns.token': 'the word is "Token" in this language too',
  'de-DE/agents:clients.columns.state': 'the word is "Status" in this language too',
  'de-DE/agents:list.status': 'the word is "Status" in this language too',
  'de-DE/agents:tokens.columns.state': 'the word is "Status" in this language too',
  'de-DE/approvals:filters.status': 'the word is "Status" in this language too',
  'de-DE/insights:filters.status': 'the word is "Status" in this language too',
  'de-CH/insights:filters.status': 'the word is "Status" in this language too',
  'sv/insights:filters.status': 'the word is "Status" in this language too',
  'nb/insights:filters.status': 'the word is "Status" in this language too',
  'nl/insights:filters.status': 'the word is "Status" in this language too',
  'da/insights:filters.status': 'the word is "Status" in this language too',
  'de-CH/agents:clients.columns.state': 'the word is "Status" in this language too',
  'de-CH/agents:list.status': 'the word is "Status" in this language too',
  'de-CH/agents:tokens.columns.state': 'the word is "Status" in this language too',
  'de-CH/approvals:filters.status': 'the word is "Status" in this language too',
  'sv/agents:clients.columns.state': 'the word is "Status" in this language too',
  'sv/agents:list.status': 'the word is "Status" in this language too',
  'sv/agents:tokens.columns.state': 'the word is "Status" in this language too',
  'sv/approvals:filters.status': 'the word is "Status" in this language too',
  'nb/agents:clients.columns.state': 'the word is "Status" in this language too',
  'nb/agents:list.status': 'the word is "Status" in this language too',
  'nb/agents:tokens.columns.state': 'the word is "Status" in this language too',
  'nb/approvals:filters.status': 'the word is "Status" in this language too',
  'nl/agents:clients.columns.state': 'the word is "Status" in this language too',
  'nl/agents:list.status': 'the word is "Status" in this language too',
  'nl/agents:tokens.columns.state': 'the word is "Status" in this language too',
  'nl/approvals:filters.status': 'the word is "Status" in this language too',
  'da/agents:clients.columns.state': 'the word is "Status" in this language too',
  'da/agents:list.status': 'the word is "Status" in this language too',
  'da/agents:tokens.columns.state': 'the word is "Status" in this language too',
  'da/approvals:filters.status': 'the word is "Status" in this language too',
  'de-DE/agents:form.name': 'German says "Name", as the contact forms beside it do',
  'de-DE/agents:tokens.columns.name': 'German says "Name", as the contact forms beside it do',
  'de-DE/agents:tokens.form.name': 'German says "Name", as the contact forms beside it do',
  'de-CH/agents:form.name': 'German says "Name", as the contact forms beside it do',
  'de-CH/agents:tokens.columns.name': 'German says "Name", as the contact forms beside it do',
  'de-CH/agents:tokens.form.name': 'German says "Name", as the contact forms beside it do',
  'de-DE/agents:list.name': 'the word is "Agent" in this language too',
  'de-CH/agents:list.name': 'the word is "Agent" in this language too',
  'fr/agents:list.name': 'the word is "Agent" in this language too',
  'sv/agents:list.name': 'the word is "Agent" in this language too',
  'nb/agents:list.name': 'the word is "Agent" in this language too',
  'da/agents:list.name': 'the word is "Agent" in this language too',
  'de-DE/approvals:detail.agent': 'the word is "Agent" in this language too',
  'de-DE/approvals:filters.agent': 'the word is "Agent" in this language too',
  'de-CH/approvals:detail.agent': 'the word is "Agent" in this language too',
  'de-CH/approvals:filters.agent': 'the word is "Agent" in this language too',
  'fr/approvals:detail.agent': 'the word is "Agent" in this language too',
  'fr/approvals:filters.agent': 'the word is "Agent" in this language too',
  'sv/approvals:detail.agent': 'the word is "Agent" in this language too',
  'sv/approvals:filters.agent': 'the word is "Agent" in this language too',
  'nb/approvals:detail.agent': 'the word is "Agent" in this language too',
  'nb/approvals:filters.agent': 'the word is "Agent" in this language too',
  'nl/approvals:detail.agent': 'the word is "Agent" in this language too',
  'nl/approvals:filters.agent': 'the word is "Agent" in this language too',
  'da/approvals:detail.agent': 'the word is "Agent" in this language too',
  'da/approvals:filters.agent': 'the word is "Agent" in this language too',
  'it/agents:tabs.policy': 'the word is "Policy" in this language too, as the connect page says',
  'sv/agents:tabs.policy': 'the word is "Policy" in this language too, as the connect page says',
  'nb/agents:tabs.policy': 'the word is "Policy" in this language too, as the connect page says',
  'it/agents:policy.label': 'the word is "Policy" in this language too (the tab of the same name)',
  'sv/agents:policy.label': 'the word is "Policy" in this language too (the tab of the same name)',
  'nb/agents:policy.label': 'the word is "Policy" in this language too (the tab of the same name)',
  'fr/agents:title': 'the word is "Agents" in this language too',
  'fr/shell:commands.agents': 'the word is "Agents" in this language too',
  'nl/agents:title': 'the word is "Agents" in this language too',
  'nl/shell:commands.agents': 'the word is "Agents" in this language too',
  'fr/shell:settings.nav.agents': 'the word is "Agents" in this language too',
  'nl/shell:settings.nav.agents': 'the word is "Agents" in this language too',
  'fr/agents:categories.note': 'French says "Notes", as the timeline does',
  'it/approvals:detail.record': 'the word is "Record" in this language too',
  'nl/approvals:detail.record': 'the word is "Record" in this language too',
  'fr/approvals:filters.command': 'the word is "Action" in this language too',
  'nl/approvals:filters.label': 'Dutch says "Filters", as the contact lists do',
  'de-DE/approvals:record.lead': 'the word is "Lead" in this language too',
  'de-CH/approvals:record.lead': 'the word is "Lead" in this language too',
  'es/approvals:record.lead': 'the word is "Lead" in this language too',
  'it/approvals:record.lead': 'the word is "Lead" in this language too',
  'sv/approvals:record.lead': 'the word is "Lead" in this language too',
  'nb/approvals:record.lead': 'the word is "Lead" in this language too',
  'nl/approvals:record.lead': 'the word is "Lead" in this language too',
  'da/approvals:record.lead': 'the word is "Lead" in this language too',
  'de-DE/approvals:record.person': 'the word is "Person" in this language too',
  'de-CH/approvals:record.person': 'the word is "Person" in this language too',
  'sv/approvals:record.person': 'the word is "Person" in this language too',
  'nb/approvals:record.person': 'the word is "Person" in this language too',
  'da/approvals:record.person': 'the word is "Person" in this language too',
  // The Reports page (reports/06).
  'reports:filters.pipelineOfLine': 'placeholders and signs only',
  'reports:key': 'placeholders and signs only',
  'reports:withKind': 'placeholders and signs only',
  'reports:none': 'a dash for "no figure", the same in every language',
  'reports:kind.arr': 'the abbreviation (annual recurring revenue) SaaS teams use in every market',
  'de-DE/reports:arrAmount': 'German writes the abbreviation after the amount too',
  'de-CH/reports:arrAmount': 'German writes the abbreviation after the amount too',
  'de-DE/reports:tabs.pipeline': 'German says "Pipeline", as the settings do ("Neue Pipeline")',
  'de-CH/reports:tabs.pipeline': 'German says "Pipeline", as the settings do ("Neue Pipeline")',
  'de-DE/reports:filters.pipeline': 'German says "Pipeline", as the settings do ("Neue Pipeline")',
  'de-CH/reports:filters.pipeline': 'German says "Pipeline", as the settings do ("Neue Pipeline")',
  'de-DE/reports:groupBy.pipeline': 'German says "Pipeline", as the settings do ("Neue Pipeline")',
  'de-CH/reports:groupBy.pipeline': 'German says "Pipeline", as the settings do ("Neue Pipeline")',
  'fr/reports:tabs.pipeline': 'French says "pipeline", as the settings do ("Pipelines de vente")',
  'fr/reports:filters.pipeline': 'French says "pipeline", as the settings do ("Pipelines de vente")',
  'fr/reports:groupBy.pipeline': 'French says "pipeline", as the settings do ("Pipelines de vente")',
  'it/reports:tabs.pipeline': 'Italian says "pipeline", as the settings do ("Pipeline di vendita")',
  'it/reports:filters.pipeline': 'Italian says "pipeline", as the settings do ("Pipeline di vendita")',
  'it/reports:groupBy.pipeline': 'Italian says "pipeline", as the settings do ("Pipeline di vendita")',
  'de-DE/reports:conversion.median': 'the word is "Median" in this language too',
  'de-CH/reports:conversion.median': 'the word is "Median" in this language too',
  'sv/reports:conversion.median': 'the word is "Median" in this language too',
  'nb/reports:conversion.median': 'the word is "Median" in this language too',
  'da/reports:conversion.median': 'the word is "Median" in this language too',
  'fr/reports:tabs.conversion': 'the word is "Conversion" in this language too',
  'fr/reports:conversion.rate': 'the word is "Conversion" in this language too',
  'fr/reports:conversion.source': 'the word is "Source" in this language too',
  'fr/reports:drill.when': 'the word is "Date" in this language too',
  'sv/reports:filters.period': 'the word is "Period" in this language too',
  'nl/reports:interval.week': 'the word is "Week" in this language too',
};

describe('catalogues', () => {
  it('exist for exactly the supported locales and namespaces', () => {
    expect(Object.keys(resources).sort()).toEqual([...LOCALES].sort());
    for (const locale of LOCALES) {
      expect(Object.keys(resources[locale] ?? {}).sort(), locale).toEqual([...NAMESPACES].sort());
    }
  });

  describe.each(LOCALES.filter((l) => l !== DEFAULT_LOCALE))('%s', (locale) => {
    it.each(NAMESPACES)('%s has the keys and placeholders of en-US', (ns) => {
      const ours = flatten(resources[locale]?.[ns]);
      const theirs = english(ns);
      expect([...ours.keys()].sort()).toEqual([...theirs.keys()].sort());
      for (const [key, message] of ours) {
        const want = placeholders(parse(theirs.get(key) ?? ''));
        expect(placeholders(parse(message)), `${locale}/${ns}:${key}`).toEqual(want);
      }
    });

    it.each(NAMESPACES)('%s is written in the language, not left in English', (ns) => {
      if (locale.startsWith('en-')) return; // English for another market
      const theirs = english(ns);
      for (const [key, message] of flatten(resources[locale]?.[ns])) {
        if (`${ns}:${key}` in sameAsEnglish || `${locale}/${ns}:${key}` in sameAsEnglish) continue;
        expect(message, `${locale}/${ns}:${key} is the English text`).not.toBe(theirs.get(key));
      }
    });
  });

  it.each(NAMESPACES)('en-US %s messages parse as ICU', (ns) => {
    for (const [key, message] of english(ns)) {
      expect(() => parse(message), key).not.toThrow();
      expect(message.trim(), key).not.toBe('');
    }
  });

  it('de-CH never writes ß', () => {
    for (const ns of NAMESPACES) {
      for (const [key, message] of flatten(resources['de-CH']?.[ns])) {
        expect(message, `de-CH/${ns}:${key}`).not.toContain('ß');
      }
    }
  });

  it('de-CH quotes with guillemets «…», never the German „…“', () => {
    for (const ns of NAMESPACES) {
      for (const [key, message] of flatten(resources['de-CH']?.[ns])) {
        expect(message, `de-CH/${ns}:${key}`).not.toMatch(/[„“]/);
      }
    }
  });

  // Italian elides with the typographic apostrophe (un’altra, l’elenco), as every Italian catalogue does,
  // and Danish quotes with »…« (CLAUDE.md "Translations are written for the market"; the outreach and
  // insights catalogues once broke both).
  it('it elides with ’, never a straight apostrophe', () => {
    for (const ns of NAMESPACES) {
      for (const [key, message] of flatten(resources['it']?.[ns])) {
        expect(message, `it/${ns}:${key}`).not.toMatch(/\p{L}'\p{L}/u);
      }
    }
  });

  it('da quotes with »…«, never ”…” or „…“', () => {
    for (const ns of NAMESPACES) {
      for (const [key, message] of flatten(resources['da']?.[ns])) {
        expect(message, `da/${ns}:${key}`).not.toMatch(/[„“”]/);
      }
    }
  });

  // French puts a non-breaking space (U+202F or U+00A0) before ? ! ; and :, so the sign never wraps onto
  // a line of its own (CLAUDE.md "Translations are written for the market": French typography).
  const frenchBreakingSpace = / [?!;:]/u;

  it('fr never puts a breaking space before ? ! ; or :', () => {
    for (const ns of NAMESPACES) {
      for (const [key, message] of flatten(resources['fr']?.[ns])) {
        expect(message, `fr/${ns}:${key}`).not.toMatch(frenchBreakingSpace);
      }
    }
  });

  it('would catch a breaking space before French punctuation and pass a non-breaking one', () => {
    for (const bad of ['oublié ?', 'Notification :', 'Attention !', 'a ; b']) {
      expect(bad, bad).toMatch(frenchBreakingSpace);
    }
    for (const good of ['oublié ?', 'Notification :', 'https://example.com', '{count, plural}']) {
      expect(good, good).not.toMatch(frenchBreakingSpace);
    }
  });

  // The British counterpart of the ß check: en-GB is skipped by "not left in English", so this keeps
  // American-only spellings out of it (.agents/review-context.md "localisation": en-GB spelling distinct
  // from en-US). Only forms British English never uses; -ize is left alone (Oxford spelling takes it).
  const americanOnly = new RegExp(
    String.raw`(?<!\p{L})(` +
      [
        'color(s|ed|ing|ful)?',
        'favor(s|ed|ing|ite|ites)?',
        'behavior(s|al)?',
        'honor(s|ed|ing)?',
        'labor(s|ed)?',
        'neighbor(s|hood)?',
        'cancel(ed|ing)',
        'label(ed|ing)',
        'travel(ed|ing|er)',
        'model(ed|ing)',
        'center(s|ed)?',
        'catalog(s|ed)?',
        'gray',
        'defense',
        'offense',
        'analyz(e|es|ed|ing)',
        'paralyz(e|es|ed|ing)',
        'enroll(s|ment)?',
        'fulfill(s|ment)?',
      ].join('|') +
      String.raw`)(?!\p{L})`,
    'iu',
  );

  it('en-GB writes British spellings, not American ones', () => {
    for (const ns of NAMESPACES) {
      for (const [key, message] of flatten(resources['en-GB']?.[ns])) {
        expect(message, `en-GB/${ns}:${key}`).not.toMatch(americanOnly);
      }
    }
  });

  it('would catch American spellings and pass British ones', () => {
    for (const us of ['Color', 'Favorites', 'Canceled', 'the center', 'Catalog', 'Analyze', 'labeled']) {
      expect(us, us).toMatch(americanOnly);
    }
    for (const gb of [
      'Colour',
      'Favourites',
      'Cancelled',
      'the centre',
      'Catalogue',
      'Analyse',
      'labelled',
      'Organization',
    ]) {
      expect(gb, gb).not.toMatch(americanOnly);
    }
  });

  it('formal German and French address the reader formally', () => {
    const all = (locale: string) =>
      NAMESPACES.flatMap((ns) => [...flatten(resources[locale]?.[ns]).values()]).join('\n');
    const word = (words: string) => new RegExp(`(?<!\\p{L})(${words})(?!\\p{L})`, 'iu');
    expect(all('de-DE')).not.toMatch(word('du|dich|dir|dein|deine|deinen|deinem|deiner'));
    expect(all('de-CH')).not.toMatch(word('du|dich|dir|dein|deine|deinen|deinem|deiner'));
    expect(all('fr')).not.toMatch(word('tu|toi|ton|ta|tes'));
  });

  // A report row's button shows showDeals and is named by showDealsOf, so the name has to begin with
  // the text the button shows (WCAG 2.5.3 Label in Name: a voice-control user says what they see).
  const nameStartsWithLabel = (label: string | undefined, name: string | undefined) =>
    label !== undefined && label !== '' && name?.startsWith(label) === true;

  it('names each report row button by a name that begins with the text it shows, in every locale', () => {
    for (const locale of LOCALES) {
      const reports = flatten(resources[locale]?.['reports']);
      const label = reports.get('showDeals');
      const name = reports.get('showDealsOf');
      expect(
        nameStartsWithLabel(label, name),
        `${locale}/reports: "${String(name)}" / "${String(label)}"`,
      ).toBe(true);
    }
  });

  // The blocked list's "Let back in" button is named by letBackInLabel (docs/SPEC.md: a button's name
  // contains the text it shows, WCAG 2.5.3).
  it('names each "Let back in" button by a name that begins with the text it shows, in every locale', () => {
    for (const locale of LOCALES) {
      const members = flatten(resources[locale]?.['members']);
      const label = members.get('blocked.letBackIn');
      const name = members.get('blocked.letBackInLabel');
      expect(
        nameStartsWithLabel(label, name),
        `${locale}/members: "${String(name)}" / "${String(label)}"`,
      ).toBe(true);
    }
  });

  // docs/decisions/2026-12-19-the-product-is-called-salescraft.md: the product is called "SalesCraft", the
  // same in every language, in the app's name, the page title and the name of the system's own changes.
  const productName = english('common').get('appName');
  const productNameKeys = ['appName', 'timeline.actor.system', 'timeline.audit.who.system'];

  it('calls the product "SalesCraft" in every locale', () => {
    expect(productName).toBe('SalesCraft');
    for (const locale of LOCALES) {
      const common = flatten(resources[locale]?.['common']);
      for (const key of productNameKeys) {
        expect(common.get(key), `${locale}/common:${key}`).toBe(productName);
      }
    }
  });

  it('titles the page with the product name', () => {
    const html = readFileSync(join(process.cwd(), 'index.html'), 'utf8');
    expect(/<title>([^<]*)<\/title>/.exec(html)?.[1]).toBe(productName);
  });

  it('would catch a row button name that does not begin with its label', () => {
    expect(nameStartsWithLabel('Verkaufschancen anzeigen', 'Verkaufschancen von {name} anzeigen')).toBe(
      false,
    );
    expect(nameStartsWithLabel('Verkoopkansen tonen', 'Verkoopkansen van {name} tonen')).toBe(false);
    expect(nameStartsWithLabel(undefined, 'Show deals: {name}')).toBe(false);
    expect(nameStartsWithLabel('Show deals', 'Show deals: {name}')).toBe(true);
    expect(nameStartsWithLabel('Voir les affaires', 'Voir les affaires\u202f: {name}')).toBe(true);
  });
});
