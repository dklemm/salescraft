// Before any test: crmd answers /readyz (scripts/e2e.sh starts the runner as soon as the workspace
// exists; crmd may still be starting its listener).
import { request } from '@playwright/test';

import { env } from './env';

export default async function globalSetup(): Promise<void> {
  const api = await request.newContext({ baseURL: env.baseURL });
  const deadline = Date.now() + 60_000;
  try {
    for (;;) {
      const status = await api.get('/readyz', { timeout: 2_000 }).then(
        (r) => r.status(),
        () => 0,
      );
      if (status === 200) return;
      if (Date.now() > deadline)
        throw new Error(`crmd at ${env.baseURL} was not ready within 60 s (last status ${String(status)})`);
      await new Promise((resolve) => setTimeout(resolve, 500));
    }
  } finally {
    await api.dispose();
  }
}
