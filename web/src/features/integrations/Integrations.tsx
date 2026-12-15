import { CaptureTokens } from './CaptureTokens';

/**
 * Settings › Integrations (docs/SPEC.md R-5.1.19): how other apps reach the workspace. Capture tokens
 * for now; products' ingest keys and PQL rules join them (docs/proposals/inbound.md §3 "Web").
 */
export function Integrations() {
  return <CaptureTokens />;
}
