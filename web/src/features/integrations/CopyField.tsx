import { useEffect, useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { Button, FormField, Icon, Textarea, TextInput } from '../../ui/base';
import a11y from '../../ui/base/a11y.module.css';
import styles from './Integrations.module.css';

/** How long "Copied" shows on the button after a copy, in milliseconds. */
const COPIED_FOR = 2000;

/** Copies the text to the clipboard: true when it was, false when the browser refused. */
async function copy(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    // An insecure context or a denied permission: the text stays selectable in the field.
    return false;
  }
}

/**
 * The copy button beside a field, named for what it copies ("Copy token"); "Copied" for a moment after,
 * said to screen readers too; a refusal says to copy it by hand.
 */
function CopyButton({ text, label, statusId }: { text: string; label: string; statusId: string }) {
  const { t } = useTranslation('integrations');
  const [state, setState] = useState<'idle' | 'copied' | 'failed'>('idle');
  useEffect(() => {
    if (state !== 'copied') return undefined;
    const timer = setTimeout(() => {
      setState('idle');
    }, COPIED_FOR);
    return () => {
      clearTimeout(timer);
    };
  }, [state]);
  return (
    <>
      <Button
        size="sm"
        icon={state === 'copied' ? <Icon.Check size={14} /> : undefined}
        aria-describedby={statusId}
        onClick={() => {
          void copy(text).then((ok) => {
            setState(ok ? 'copied' : 'failed');
          });
        }}
      >
        {state === 'copied' ? t('copy.copied') : label}
      </Button>
      <span role="status" className={a11y['visuallyHidden']} id={statusId}>
        {{ idle: '', copied: t('copy.done'), failed: t('copy.failed') }[state]}
      </span>
    </>
  );
}

/**
 * A secret or a snippet to take away (docs/SPEC.md R-5.1.19): read-only, selected whole on focus, with a
 * copy button beside it. `multiline` shows it in a box of its lines, unwrapped (a `curl` example).
 */
export function CopyField({
  label,
  copyLabel,
  value,
  multiline = false,
}: {
  label: string;
  /** The copy button's text, naming what it copies: "Copy token". */
  copyLabel: string;
  value: string;
  multiline?: boolean;
}) {
  const statusId = useId();
  const select = (e: { target: HTMLInputElement | HTMLTextAreaElement }) => {
    e.target.select();
  };
  return (
    <div className={styles['copyRow']}>
      <FormField label={label} className={styles['copyInput']}>
        {multiline ? (
          <Textarea
            readOnly
            spellCheck={false}
            wrap="off"
            rows={value.split('\n').length}
            className={styles['code']}
            value={value}
            onFocus={select}
          />
        ) : (
          <TextInput
            readOnly
            spellCheck={false}
            autoComplete="off"
            className={styles['mono']}
            value={value}
            onFocus={select}
          />
        )}
      </FormField>
      <CopyButton text={value} label={copyLabel} statusId={statusId} />
    </div>
  );
}
