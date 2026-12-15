// The pages of the sidebar's navigation, in order (docs/SPEC.md R-5.1.2). Later proposals extend this
// list: crm-core adds Today, Deals, Leads, People and Organisations; agents Approvals and Insights;
// reports Reports. Each page is also a palette command ("Go to …") with its `g` shortcut (R-5.1.5).
import { HomeGlyph, MembersGlyph, type Glyph } from './glyphs';

export interface NavPage {
  /** The path, which is also the id of the page's palette command. */
  to: string;
  /** The page's name, a key of the shell catalogue. */
  label: 'nav.home' | 'nav.members';
  icon: Glyph;
  /** The letter after `g` that goes to the page; the same in every language. */
  key: string;
}

export const NAV: readonly NavPage[] = [
  { to: '/', label: 'nav.home', icon: HomeGlyph, key: 'h' },
  { to: '/members', label: 'nav.members', icon: MembersGlyph, key: 'm' },
];

/** Whether the page at `to` is the one showing at `path`. */
export function isCurrent(to: string, path: string): boolean {
  return to === '/' ? path === '/' : path === to || path.startsWith(`${to}/`);
}
