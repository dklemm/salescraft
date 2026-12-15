// A note's Markdown, rendered without raw HTML (docs/proposals/crm-core.md §2, docs/SPEC.md R-3.7.5):
// react-markdown builds React elements (no innerHTML, so the CSP holds), HTML written in a note is shown
// as the text it is, links only for http(s) and mailto open in a new tab without the opener, and
// images are left out, so stored text can load nothing (§3.13 "stored text is data").
import type { ComponentProps } from 'react';
import ReactMarkdown, { defaultUrlTransform } from 'react-markdown';

import styles from './Timeline.module.css';

/** A link's address when it is one a note may link to (http, https, mailto), else "". */
export function noteUrl(url: string): string {
  const safe = defaultUrlTransform(url);
  return /^(https?:|mailto:)/i.test(safe) ? safe : '';
}

function NoteLink({ href, children }: ComponentProps<'a'>) {
  if (href === undefined || href === '') return <>{children}</>;
  return (
    <a href={href} target="_blank" rel="noopener noreferrer nofollow">
      {children}
    </a>
  );
}

export function Markdown({ text }: { text: string }) {
  return (
    <div className={styles['markdown']}>
      <ReactMarkdown
        urlTransform={noteUrl}
        disallowedElements={['img']}
        unwrapDisallowed
        components={{ a: NoteLink }}
      >
        {text}
      </ReactMarkdown>
    </div>
  );
}
