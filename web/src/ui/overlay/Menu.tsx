import * as MenuPrimitive from '@radix-ui/react-dropdown-menu';
import { createContext, useCallback, useContext, useRef, type ReactElement, type ReactNode } from 'react';

import { Icon } from '../base';
import { cx } from '../base/cx';
import styles from './Floating.module.css';
import { useInertOutside } from './inertOutside';
import type { OpenStateProps } from './useOpenState';

export type MenuProps = OpenStateProps & {
  /** Opens it: a Button or IconButton with its own label (a menu button, aria-haspopup). */
  trigger: ReactElement;
  children: ReactNode;
  side?: 'top' | 'right' | 'bottom' | 'left';
  align?: 'start' | 'center' | 'end';
  /**
   * Modal (default): the page behind is inert and does not scroll while the menu is open. Its scroll
   * lock injects a <style> element, which the page's CSP nonce allows (docs/SPEC.md R-4.2.3).
   */
  modal?: boolean;
};

/**
 * Where a chosen MenuItem leaves its action until the menu has closed and given the focus back to its
 * trigger. Run at once, an action that opens a dialog (a danger item's Confirm) would mount the dialog
 * while the closing menu still holds the focus: the dialog would then remember no element to return the
 * focus to, and the menu's own return of the focus would land behind the dialog.
 */
const DeferAction = createContext<((action: () => void) => void) | null>(null);

/**
 * A menu of actions or choices (Radix DropdownMenu, the APG menu button): arrows move, typing jumps,
 * Enter or Space chooses, Esc closes and the focus returns to the trigger. A chosen item's action runs
 * once the menu has closed and the focus is back on the trigger.
 */
export function Menu({
  trigger,
  children,
  side = 'bottom',
  align = 'start',
  modal = true,
  open,
  defaultOpen,
  onOpenChange,
}: MenuProps) {
  const pendingRef = useRef<(() => void) | null>(null);
  const defer = useCallback((action: () => void) => {
    pendingRef.current = action;
  }, []);
  // Radix only hides the page with aria-hidden; inert also takes it out of the focus order.
  const inertRef = useInertOutside(modal);
  return (
    <MenuPrimitive.Root
      modal={modal}
      {...(open !== undefined && { open })}
      {...(defaultOpen !== undefined && { defaultOpen })}
      {...(onOpenChange && { onOpenChange })}
    >
      <MenuPrimitive.Trigger asChild>{trigger}</MenuPrimitive.Trigger>
      <MenuPrimitive.Portal>
        <MenuPrimitive.Content
          ref={inertRef}
          className={cx(styles['surface'], styles['menu'])}
          side={side}
          align={align}
          sideOffset={4}
          collisionPadding={8}
          onCloseAutoFocus={() => {
            // Radix's own handler runs next and puts the focus back on the trigger; the action runs
            // after it, so a dialog it opens takes the focus from the trigger and gives it back there.
            const action = pendingRef.current;
            pendingRef.current = null;
            if (action) queueMicrotask(action);
          }}
        >
          <DeferAction.Provider value={defer}>{children}</DeferAction.Provider>
        </MenuPrimitive.Content>
      </MenuPrimitive.Portal>
    </MenuPrimitive.Root>
  );
}

export interface MenuItemProps {
  children: ReactNode;
  /**
   * Chosen with a click, Enter or Space: the menu closes, gives the focus back to its trigger, and then
   * this runs.
   */
  onSelect: () => void;
  /** An icon before the text, from ui/base's Icon. */
  icon?: ReactNode;
  /**
   * danger: the item destroys or takes away. It then asks with a Confirm: its onSelect opens a
   * controlled Confirm (`open`, `onOpenChange`) rendered beside the Menu, never inside it (the menu's
   * content unmounts as it closes). The Confirm takes the focus from the trigger and returns it there.
   */
  tone?: 'default' | 'danger';
  disabled?: boolean;
}

/** An action in a menu. */
export function MenuItem({ children, onSelect, icon, tone = 'default', disabled }: MenuItemProps) {
  const defer = useContext(DeferAction);
  return (
    <MenuPrimitive.Item
      className={cx(styles['item'], tone === 'danger' && styles['danger'])}
      onSelect={() => {
        if (defer) defer(onSelect);
        else onSelect();
      }}
      {...(disabled !== undefined && { disabled })}
    >
      {icon}
      {children}
    </MenuPrimitive.Item>
  );
}

/** A heading over a group of items, or a line of context (who is signed in); not an item. */
export function MenuLabel({ children }: { children: ReactNode }) {
  return <MenuPrimitive.Label className={styles['label']}>{children}</MenuPrimitive.Label>;
}

/** A line between groups of items. */
export function MenuSeparator() {
  return <MenuPrimitive.Separator className={styles['separator']} />;
}

export interface MenuRadioGroupProps {
  value: string;
  onValueChange: (value: string) => void;
  children: ReactNode;
}

/** One choice of several (a language, a theme): MenuRadioItems, the chosen one ticked. */
export function MenuRadioGroup({ value, onValueChange, children }: MenuRadioGroupProps) {
  return (
    <MenuPrimitive.RadioGroup value={value} onValueChange={onValueChange}>
      {children}
    </MenuPrimitive.RadioGroup>
  );
}

export interface MenuRadioItemProps {
  value: string;
  children: ReactNode;
  /** The language of the text, when it is not the page's (a language's own name). */
  lang?: string;
  disabled?: boolean;
}

/** A choice in a MenuRadioGroup (menuitemradio, aria-checked). */
export function MenuRadioItem({ value, children, lang, disabled }: MenuRadioItemProps) {
  return (
    <MenuPrimitive.RadioItem
      className={cx(styles['item'], styles['choice'])}
      value={value}
      {...(lang !== undefined && { lang })}
      {...(disabled !== undefined && { disabled })}
    >
      <MenuPrimitive.ItemIndicator className={styles['indicator']}>
        <Icon.Check size={14} />
      </MenuPrimitive.ItemIndicator>
      {children}
    </MenuPrimitive.RadioItem>
  );
}

export interface MenuCheckboxItemProps {
  checked: boolean;
  onCheckedChange: (checked: boolean) => void;
  children: ReactNode;
  disabled?: boolean;
}

/** An on/off setting in a menu (menuitemcheckbox, aria-checked). */
export function MenuCheckboxItem({ checked, onCheckedChange, children, disabled }: MenuCheckboxItemProps) {
  return (
    <MenuPrimitive.CheckboxItem
      className={cx(styles['item'], styles['choice'])}
      checked={checked}
      onCheckedChange={onCheckedChange}
      {...(disabled !== undefined && { disabled })}
    >
      <MenuPrimitive.ItemIndicator className={styles['indicator']}>
        <Icon.Check size={14} />
      </MenuPrimitive.ItemIndicator>
      {children}
    </MenuPrimitive.CheckboxItem>
  );
}

export interface MenuSubProps {
  /** The item that opens the submenu ("Language"). */
  label: ReactNode;
  icon?: ReactNode;
  children: ReactNode;
}

/** A submenu: opened by hovering its item, the right arrow, Enter or Space; the left arrow returns. */
export function MenuSub({ label, icon, children }: MenuSubProps) {
  return (
    <MenuPrimitive.Sub>
      <MenuPrimitive.SubTrigger className={cx(styles['item'], styles['subTrigger'])}>
        {icon}
        {label}
        <span className={styles['subArrow']} aria-hidden="true">
          <Icon.ChevronDown size={14} />
        </span>
      </MenuPrimitive.SubTrigger>
      <MenuPrimitive.Portal>
        <MenuPrimitive.SubContent
          className={cx(styles['surface'], styles['menu'])}
          sideOffset={4}
          collisionPadding={8}
        >
          {children}
        </MenuPrimitive.SubContent>
      </MenuPrimitive.Portal>
    </MenuPrimitive.Sub>
  );
}
