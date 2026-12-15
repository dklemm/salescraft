import { Component, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { ApiError } from '../api/client';
import { useApi } from '../api/context';
import { report, unseenByServer } from '../api/report';
import { ErrorMessage } from './messages';

interface BoundaryProps {
  onError: (error: unknown) => void;
  fallback: (error: unknown) => ReactNode;
  /** When it changes, children that failed render again. */
  resetKey: unknown;
  children: ReactNode;
}

/** Shows the fallback instead of children that failed to render, and passes the error on. */
class Boundary extends Component<BoundaryProps, { failed: boolean; error: unknown }> {
  override state: { failed: boolean; error: unknown } = { failed: false, error: undefined };

  static getDerivedStateFromError(error: unknown) {
    return { failed: true, error };
  }

  override componentDidCatch(error: unknown) {
    this.props.onError(error);
  }

  override componentDidUpdate(previous: BoundaryProps) {
    if (this.state.failed && !Object.is(previous.resetKey, this.props.resetKey)) {
      this.setState({ failed: false, error: undefined });
    }
  }

  override render() {
    return this.state.failed ? this.props.fallback(this.state.error) : this.props.children;
  }
}

function Failed({ inside, error }: { inside: boolean; error: unknown }) {
  const { t } = useTranslation('common');
  // A request's failure (a page's chunk that could not be loaded is one) says what went wrong, as a
  // failed request does on a screen; anything else is the general error.
  const alert =
    error instanceof ApiError ? (
      <ErrorMessage error={error} />
    ) : (
      <p role="alert" className="error">
        {t('errors.generic')}
      </p>
    );
  // Inside a page that has its main landmark already (the shell's), only the alert.
  return inside ? alert : <main className="auth">{alert}</main>;
}

/**
 * A page that fails to render shows the general error, not an empty screen, and the failure is
 * reported (POST /v1/client-errors). A failed request that reaches it (a page's chunk that could not
 * be loaded, app/lazy.tsx) is shown and reported as a failed request is (api/queries.ts): its own
 * message, and a report only when no server log has seen it. Give it a key, or a resetKey, that changes with the page, so the
 * next page renders again: a key builds what it wraps afresh, a resetKey only renders it again after a
 * failure. `inside` is for a boundary within the shell's main landmark: its error adds no landmark.
 */
export function ErrorBoundary({
  children,
  resetKey,
  inside = false,
}: {
  children: ReactNode;
  resetKey?: unknown;
  inside?: boolean;
}) {
  const api = useApi();
  return (
    <Boundary
      fallback={(error) => <Failed inside={inside} error={error} />}
      resetKey={resetKey}
      onError={(error) => {
        if (!(error instanceof ApiError)) report(api, 'render', error);
        else if (unseenByServer(error)) report(api, 'network', error);
      }}
    >
      {children}
    </Boundary>
  );
}
