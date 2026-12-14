import { createContext, use, type ReactNode } from 'react';

import type { Api } from './client';

const ApiContext = createContext<Api | null>(null);

/** Provides the API client to the app (tests give one with their own fetch). */
export function ApiProvider({ api, children }: { api: Api; children: ReactNode }) {
  return <ApiContext value={api}>{children}</ApiContext>;
}

/** The API client. */
export function useApi(): Api {
  const api = use(ApiContext);
  if (api === null) throw new Error('useApi outside ApiProvider');
  return api;
}
