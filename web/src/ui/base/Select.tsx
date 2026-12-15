import * as SelectPrimitive from '@radix-ui/react-select';
import { getNonce } from 'get-nonce';
import type { ComponentPropsWithRef, ReactNode } from 'react';

import { cx } from './cx';
import { useFieldControl } from './FormField';
import { Check, ChevronDown, ChevronUp } from './Icon';
import input from './Input.module.css';
import styles from './Select.module.css';

/** The page's CSP nonce for the viewport's style element, when there is one. */
function viewportNonce(): { nonce?: string } {
  const nonce = getNonce();
  return nonce ? { nonce } : {};
}

export interface SelectOption {
  /** Non-empty: an empty value is "nothing chosen", which the placeholder shows. */
  value: string;
  label: ReactNode;
  disabled?: boolean;
}

type TriggerProps = Omit<
  ComponentPropsWithRef<'button'>,
  'value' | 'defaultValue' | 'onChange' | 'children' | 'type' | 'dir'
>;

export type SelectProps = TriggerProps & {
  options: readonly SelectOption[];
  /** The chosen value; "" or undefined shows the placeholder. */
  value?: string;
  defaultValue?: string;
  onValueChange?: (value: string) => void;
  /** Shown while nothing is chosen. */
  placeholder?: ReactNode;
  /** The form field name: a hidden native select carries the value in a form submission. */
  name?: string;
  required?: boolean;
  disabled?: boolean;
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
};

/**
 * A choice of one from a list (Radix Select: a combobox button and a listbox, typeahead, arrows,
 * Enter, Esc). Inside a FormField the button is labelled, described and marked invalid by it.
 */
export function Select({
  options,
  value,
  defaultValue,
  onValueChange,
  placeholder,
  name,
  required,
  disabled,
  open,
  onOpenChange,
  className,
  ...trigger
}: SelectProps) {
  const control = useFieldControl(trigger);
  return (
    <SelectPrimitive.Root
      {...(value !== undefined && { value })}
      {...(defaultValue !== undefined && { defaultValue })}
      {...(onValueChange && { onValueChange })}
      {...(name !== undefined && { name })}
      {...(required !== undefined && { required })}
      {...(disabled !== undefined && { disabled })}
      {...(open !== undefined && { open })}
      {...(onOpenChange && { onOpenChange })}
    >
      <SelectPrimitive.Trigger className={cx(input['control'], styles['trigger'], className)} {...control}>
        <span className={styles['value']}>
          <SelectPrimitive.Value placeholder={placeholder} />
        </span>
        <SelectPrimitive.Icon className={styles['chevron']}>
          <ChevronDown size={16} />
        </SelectPrimitive.Icon>
      </SelectPrimitive.Trigger>
      <SelectPrimitive.Portal>
        <SelectPrimitive.Content className={styles['content']} position="popper" sideOffset={4}>
          <SelectPrimitive.ScrollUpButton className={styles['scroll']}>
            <ChevronUp size={16} />
          </SelectPrimitive.ScrollUpButton>
          {/* The viewport injects a <style> (hiding its scrollbar); the page's CSP allows it only with the
              nonce app/csp.ts hands to get-nonce (docs/SPEC.md R-4.2.3). */}
          <SelectPrimitive.Viewport className={styles['viewport']} {...viewportNonce()}>
            {options.map((option) => (
              <SelectPrimitive.Item
                key={option.value}
                value={option.value}
                className={styles['item']}
                {...(option.disabled !== undefined && { disabled: option.disabled })}
              >
                <SelectPrimitive.ItemIndicator className={styles['indicator']}>
                  <Check size={14} />
                </SelectPrimitive.ItemIndicator>
                <SelectPrimitive.ItemText>{option.label}</SelectPrimitive.ItemText>
              </SelectPrimitive.Item>
            ))}
          </SelectPrimitive.Viewport>
          <SelectPrimitive.ScrollDownButton className={styles['scroll']}>
            <ChevronDown size={16} />
          </SelectPrimitive.ScrollDownButton>
        </SelectPrimitive.Content>
      </SelectPrimitive.Portal>
    </SelectPrimitive.Root>
  );
}
