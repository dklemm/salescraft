// A search box that follows a parameter of the address and the address that follows it (docs/SPEC.md
// R-3.3.6, R-5.1.13): what typing settles on is written to the address once, when it settles; an
// address the page did not write itself (a link, Back, Clear filters) is put in the box.
import { useEffect, useRef, useState } from 'react';

import { useSearchParams } from '../../app/router';
import { SEARCH_DEBOUNCE_MS, useDebounced } from './useDebounced';

/** The text in the box for `?<param>=` and its setter. */
export function useAddressSearch(param: string): [string, (typed: string) => void] {
  const [params, setParams] = useSearchParams();
  const inAddress = params.get(param) ?? '';
  const [typed, setTyped] = useState(inAddress);
  const settled = useDebounced(typed, SEARCH_DEBOUNCE_MS);
  const written = useRef(inAddress);
  const lastSettled = useRef(settled);
  useEffect(() => {
    if (inAddress === written.current) return;
    written.current = inAddress;
    setTyped(inAddress);
  }, [inAddress]);
  useEffect(() => {
    if (settled === lastSettled.current) return;
    lastSettled.current = settled;
    if (settled === inAddress) return;
    written.current = settled;
    setParams({ ...Object.fromEntries(params), [param]: settled });
  }, [settled, inAddress, params, setParams, param]);
  return [typed, setTyped];
}
