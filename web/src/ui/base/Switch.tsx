import * as SwitchPrimitive from '@radix-ui/react-switch';
import { useId, type ComponentPropsWithRef, type ReactNode } from 'react';

import styles from './Choice.module.css';
import { cx } from './cx';

type SwitchProps = Omit<ComponentPropsWithRef<typeof SwitchPrimitive.Root>, 'children'> & {
  /** The visible label beside the switch: names the setting, not its state. */
  label: ReactNode;
};

/** An on/off setting that applies at once (Radix Switch: role switch, Space or Enter toggles). */
export function Switch({ label, id, className, disabled, ...props }: SwitchProps) {
  const ownId = useId();
  const switchId = id ?? ownId;
  return (
    <span className={cx(styles['choice'], className)} data-disabled={disabled ? '' : undefined}>
      <SwitchPrimitive.Root
        id={switchId}
        className={styles['switch']}
        {...(disabled !== undefined && { disabled })}
        {...props}
      >
        <SwitchPrimitive.Thumb className={styles['thumb']} />
      </SwitchPrimitive.Root>
      <label className={styles['label']} htmlFor={switchId}>
        {label}
      </label>
    </span>
  );
}
