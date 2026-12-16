// Settings › Integrations' product ingest (docs/SPEC.md R-3.10.1 to R-3.10.4, R-5.1.19): a product's
// ingest keys as a TanStack Query hook over the generated client, and the pure pieces the page shows: a
// key's state and the ready examples, in shell and in Node, that sign an event as the endpoint checks it.
import { useQuery, type QueryKey } from '@tanstack/react-query';

import { call, type Schemas } from '../../api/client';
import { useApi } from '../../api/context';

export type SigningKey = Schemas['SigningKey'];
export type CreatedSigningKey = Schemas['CreatedSigningKey'];

export const ingestKeys = {
  root: ['ingest-keys'] as const,
  of: (productId: string): QueryKey => ['ingest-keys', productId],
};

/** What an ingest key command changes: the keys. */
export const keyChanges: readonly QueryKey[] = [ingestKeys.root];

/** The most characters a key's name has (R-3.10.1). */
export const KEY_NAME_MAX = 100;

/** A product's ingest keys, revoked ones too, newest first (R-3.10.1); none asked for without a product. */
export function useIngestKeys(productId: string | undefined) {
  const api = useApi();
  return useQuery({
    queryKey: ingestKeys.of(productId ?? ''),
    enabled: productId !== undefined,
    queryFn: async () =>
      (await call(api.GET('/v1/products/{id}/ingest-keys', { params: { path: { id: productId ?? '' } } })))
        .ingestKeys,
  });
}

/** Whether a key still signs: revoked for good, or in use. */
export function keyState(key: Pick<SigningKey, 'revokedAt'>): 'active' | 'revoked' {
  return key.revokedAt === undefined ? 'active' : 'revoked';
}

/** The endpoint the product's backend sends its events to, on the workspace's own address (R-3.10.3). */
export function ingestUrl(origin: string): string {
  return `${origin}/ingest/v1/events`;
}

/** One sample event, a signup, as R-3.10.4 takes it: the body the examples sign and send. */
export function sampleBody(): string {
  return JSON.stringify({
    events: [
      {
        id: 'evt-0001',
        type: 'signup',
        occurredAt: '2026-12-16T09:30:00Z',
        user: { externalId: 'user-42', email: 'ada@example.com', name: 'Ada Lovelace' },
        properties: { plan: 'trial' },
      },
    ],
  });
}

/**
 * The shell example (docs/assumptions/inbound.md#a121): signs the sample body with the secret as
 * R-3.10.3 says (hex HMAC-SHA256 of the timestamp, ".", and the body) with openssl, and sends it with
 * curl. Single-quoted: neither the secret (base64url), the key's id (a UUID) nor the body holds a quote.
 */
export function shellExample(origin: string, keyId: string, secret: string): string {
  return [
    `body='${sampleBody()}'`,
    `ts=$(date +%s)`,
    `sig=$(printf '%s.%s' "$ts" "$body" | openssl dgst -sha256 -hmac '${secret}' -r | cut -d' ' -f1)`,
    `curl -X POST '${ingestUrl(origin)}' \\`,
    `  -H 'Content-Type: application/json' \\`,
    `  -H 'X-CRM-Key-Id: ${keyId}' \\`,
    `  -H "X-CRM-Timestamp: $ts" \\`,
    `  -H "X-CRM-Signature: v1=$sig" \\`,
    `  -d "$body"`,
  ].join('\n');
}

/** The Node example (docs/assumptions/inbound.md#a121): the same request with node:crypto and fetch. */
export function nodeExample(origin: string, keyId: string, secret: string): string {
  return [
    `import { createHmac } from 'node:crypto';`,
    ``,
    `const secret = '${secret}';`,
    `const body = JSON.stringify(${JSON.stringify(JSON.parse(sampleBody()) as unknown)});`,
    `const timestamp = String(Math.floor(Date.now() / 1000));`,
    `const signature = createHmac('sha256', secret).update(\`\${timestamp}.\${body}\`).digest('hex');`,
    ``,
    `const response = await fetch('${ingestUrl(origin)}', {`,
    `  method: 'POST',`,
    `  headers: {`,
    `    'Content-Type': 'application/json',`,
    `    'X-CRM-Key-Id': '${keyId}',`,
    `    'X-CRM-Timestamp': timestamp,`,
    `    'X-CRM-Signature': \`v1=\${signature}\`,`,
    `  },`,
    `  body,`,
    `});`,
    `console.log(response.status, await response.json());`,
  ].join('\n');
}
