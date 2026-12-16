// An insight's body, the Markdown its agent wrote (docs/proposals/agents.md §3.8, docs/SPEC.md R-5.1.26):
// rendered as safe Markdown like a note (features/timeline/Markdown.tsx: React elements, no raw HTML, no
// images, links only to http(s) and mailto addresses), and each link also shows the host it goes to,
// so a link's words cannot hide where it leads. Data, never instructions (§3.13).
import type { ComponentProps } from 'react';
import ReactMarkdown from 'react-markdown';

import { noteUrl } from '../timeline/Markdown';
import styles from './Insights.module.css';

/** The host a link goes to, as shown beside it; for a mail link its address; "" when there is none. */
export function linkHost(href: string): string {
  if (/^mailto:/i.test(href)) return decodeURIComponentSafe(href.slice('mailto:'.length).split('?')[0] ?? '');
  try {
    return new URL(href).host;
  } catch {
    return '';
  }
}

function decodeURIComponentSafe(s: string): string {
  try {
    return decodeURIComponent(s);
  } catch {
    return s;
  }
}

function InsightLink({ href, children }: ComponentProps<'a'>) {
  if (href === undefined || href === '') return <>{children}</>;
  const host = linkHost(href);
  return (
    <>
      <a href={href} target="_blank" rel="noopener noreferrer nofollow">
        {children}
      </a>
      {host === '' ? null : <span className={styles['host']}> ({host})</span>}
    </>
  );
}

export function InsightMarkdown({ text }: { text: string }) {
  return (
    <div className={styles['markdown']}>
      <ReactMarkdown
        urlTransform={noteUrl}
        disallowedElements={['img']}
        unwrapDisallowed
        components={{ a: InsightLink }}
      >
        {text}
      </ReactMarkdown>
    </div>
  );
}
