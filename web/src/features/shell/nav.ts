// The pages of the sidebar's navigation, in order (docs/SPEC.md R-5.1.2). The list names every page the
// CRM has or will have soon; the sidebar and the palette show a page once the app has a route for it
// (app/routes.tsx), so a screen's own task makes it appear. Today is the home page (`/`); Leads, the
// inbox, shows a badge of its new leads (inbound/03); Lists, the prospect lists, follows Organisations (inbound/12); Approvals,
// the agents' proposals, follows Lists with a badge of the pending ones (agents/11); Insights, the agents'
// analyses, follows Approvals (agents/12); Reports, the figures over the deals (`/reports`, opening its
// first tab), follows Insights (reports/06; docs/SPEC.md R-5.1.27). Each page is also a palette command
// ("Go to …") with its `g` shortcut (R-5.1.5).
import type { Role } from '../../api/client';
import { Icon } from '../../ui/base';
import { APPROVALS_PATH } from '../approvals/api';
import {
  ApprovalsGlyph,
  DealsGlyph,
  HomeGlyph,
  InsightsGlyph,
  LeadsGlyph,
  MembersGlyph,
  OrganisationsGlyph,
  ReportsGlyph,
  SettingsGlyph,
  type Glyph,
} from './glyphs';

export interface NavPage {
  /** The path, which is also the id of the page's palette command. */
  to: string;
  /** The page's name, a key of the shell catalogue. */
  label:
    | 'nav.today'
    | 'nav.leads'
    | 'nav.deals'
    | 'nav.people'
    | 'nav.organisations'
    | 'nav.lists'
    | 'nav.approvals'
    | 'nav.insights'
    | 'nav.reports'
    | 'nav.members'
    | 'nav.settings';
  icon: Glyph;
  /** The letter after `g` that goes to the page; the same in every language. */
  key: string;
  /** Only these roles see the page (all when absent). */
  roles?: readonly Role[];
}

export const NAV: readonly NavPage[] = [
  { to: '/', label: 'nav.today', icon: HomeGlyph, key: 'h' },
  { to: '/leads', label: 'nav.leads', icon: LeadsGlyph, key: 'l' },
  { to: '/deals', label: 'nav.deals', icon: DealsGlyph, key: 'd' },
  { to: '/people', label: 'nav.people', icon: Icon.User, key: 'p' },
  { to: '/organisations', label: 'nav.organisations', icon: OrganisationsGlyph, key: 'o' },
  { to: '/lists', label: 'nav.lists', icon: Icon.ListChecks, key: 'i' },
  { to: APPROVALS_PATH, label: 'nav.approvals', icon: ApprovalsGlyph, key: 'a' },
  { to: '/insights', label: 'nav.insights', icon: InsightsGlyph, key: 'n' },
  { to: '/reports', label: 'nav.reports', icon: ReportsGlyph, key: 'r' },
  { to: '/members', label: 'nav.members', icon: MembersGlyph, key: 'm' },
  { to: '/settings', label: 'nav.settings', icon: SettingsGlyph, key: 's', roles: ['owner', 'admin'] },
];

/** The pages a person with the role sees: those the app has a route for that the role may open. */
export function visibleNav(
  role: Role,
  hasRoute: (path: string) => boolean,
  pages: readonly NavPage[] = NAV,
): NavPage[] {
  return pages.filter((p) => (p.roles === undefined || p.roles.includes(role)) && hasRoute(p.to));
}

/** Whether the page at `to` is the one showing at `path` (Today only on `/`). */
export function isCurrent(to: string, path: string): boolean {
  return to === '/' ? path === '/' : path === to || path.startsWith(`${to}/`);
}
