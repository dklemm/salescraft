import * as RadioPrimitive from '@radix-ui/react-radio-group';
import { useId, type ReactNode } from 'react';

import styles from './Choice.module.css';
import { cx } from './cx';

export interface RadioOption {
  value: string;
  label: ReactNode;
  disabled?: boolean;
}

interface RadioGroupProps {
  /** The visible name of the group. */
  label: ReactNode;
  options: readonly RadioOption[];
  value?: string;
  defaultValue?: string;
  onValueChange?: (value: string) => void;
  name?: string;
  required?: boolean;
  disabled?: boolean;
  orientation?: 'vertical' | 'horizontal';
  'aria-describedby'?: string;
  className?: string | undefined;
}

/**
 * A choice of one from a few, all in view (Radix RadioGroup: Tab enters at the chosen option, arrows
 * move and choose).
 */
export function RadioGroup({
  label,
  options,
  orientation = 'vertical',
  className,
  ...props
}: RadioGroupProps) {
  const id = useId();
  const labelId = `${id}-label`;
  return (
    <div className={cx(styles['group'], className)}>
      <span className={styles['legend']} id={labelId}>
        {label}
      </span>
      <RadioPrimitive.Root
        aria-labelledby={labelId}
        orientation={orientation}
        className={cx(styles['group'], orientation === 'horizontal' && styles['horizontal'])}
        {...props}
      >
        {options.map((option) => {
          const optionId = `${id}-${option.value}`;
          return (
            <span
              key={option.value}
              className={styles['choice']}
              data-disabled={option.disabled || props.disabled ? '' : undefined}
            >
              <RadioPrimitive.Item
                id={optionId}
                value={option.value}
                className={styles['radio']}
                {...(option.disabled !== undefined && { disabled: option.disabled })}
              >
                <RadioPrimitive.Indicator className={styles['dot']} />
              </RadioPrimitive.Item>
              <label className={styles['label']} htmlFor={optionId}>
                {option.label}
              </label>
            </span>
          );
        })}
      </RadioPrimitive.Root>
    </div>
  );
}
