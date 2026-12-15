import * as CheckboxPrimitive from '@radix-ui/react-checkbox';
import { useId, useState, type ComponentPropsWithRef, type ReactNode } from 'react';

import styles from './Choice.module.css';
import { cx } from './cx';
import { Check, Minus } from './Icon';

export type CheckedState = CheckboxPrimitive.CheckedState;

type CheckboxProps = Omit<ComponentPropsWithRef<typeof CheckboxPrimitive.Root>, 'children'> & {
  /** The visible label beside the box. */
  label: ReactNode;
};

/** A checkbox with its label (Radix Checkbox: Space toggles; "indeterminate" shows a dash). */
export function Checkbox({
  label,
  id,
  className,
  disabled,
  checked,
  defaultChecked,
  onCheckedChange,
  ...props
}: CheckboxProps) {
  const ownId = useId();
  const boxId = id ?? ownId;
  // The state Radix shows, controlled or not, so the glyph follows defaultChecked="indeterminate" too.
  const [ownState, setOwnState] = useState<CheckedState>(defaultChecked ?? false);
  const state = checked ?? ownState;
  return (
    <span className={cx(styles['choice'], className)} data-disabled={disabled ? '' : undefined}>
      <CheckboxPrimitive.Root
        id={boxId}
        className={styles['box']}
        {...(disabled !== undefined && { disabled })}
        {...(checked !== undefined && { checked })}
        {...(defaultChecked !== undefined && { defaultChecked })}
        onCheckedChange={(next) => {
          setOwnState(next);
          onCheckedChange?.(next);
        }}
        {...props}
      >
        <CheckboxPrimitive.Indicator>
          {state === 'indeterminate' ? <Minus size={14} /> : <Check size={14} />}
        </CheckboxPrimitive.Indicator>
      </CheckboxPrimitive.Root>
      <label className={styles['label']} htmlFor={boxId}>
        {label}
      </label>
    </span>
  );
}
