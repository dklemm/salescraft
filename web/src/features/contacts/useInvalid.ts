import { useCallback, useState } from 'react';

/**
 * The inputs of a form whose typed text is no value yet (a custom number "12x"), by key: while any is,
 * the form is not sent; each input says what is wrong itself.
 */
export function useInvalid() {
  const [keys, setKeys] = useState<ReadonlySet<string>>(new Set());
  const set = useCallback((key: string, valid: boolean) => {
    setKeys((current) => {
      if (valid === !current.has(key)) return current;
      const next = new Set(current);
      if (valid) next.delete(key);
      else next.add(key);
      return next;
    });
  }, []);
  // Forgets every key: for a form whose inputs all go away at once (another line chosen).
  const reset = useCallback(() => {
    setKeys((current) => (current.size === 0 ? current : new Set()));
  }, []);
  return { any: keys.size > 0, set, reset };
}
