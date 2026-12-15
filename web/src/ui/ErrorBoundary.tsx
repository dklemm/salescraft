import { Component, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { useApi } from '../api/context';
import { report } from '../api/report';

interface BoundaryProps {
  onError: (error: unknown) => void;
  fallback: ReactNode;
  /** When it changes, children that failed render again. */
  resetKey: unknown;
  children: ReactNode;
}

/** Shows the fallback instead of children that failed to render, and passes the error on. */
class Boundary extends Component<BoundaryProps, { failed: boolean }> {
  override state = { failed: false };

  static getDerivedStateFromError() {
    return { failed: true };
  }

  override componentDidCatch(error: unknown) {
    this.props.onError(error);
  }

  override componentDidUpdate(previous: BoundaryProps) {
    if (this.state.failed && !Object.is(previous.resetKey, this.props.resetKey)) {
      this.setState({ failed: false });
    }
  }

  override render() {
    return this.state.failed ? this.props.fallback : this.props.children;
  }
}

function Failed({ inside }: { inside: boolean }) {
  const { t } = useTranslation('common');
  const alert = (
    <p role="alert" className="error">
      {t('errors.generic')}
    </p>
  );
  // Inside a page that has its main landmark already (the shell's), only the alert.
  return inside ? alert : <main className="auth">{alert}</main>;
}

/**
 * A page that fails to render shows the general error, not an empty screen, and the failure is
 * reported (POST /v1/client-errors). Give it a key, or a resetKey, that changes with the page, so the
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
      fallback={<Failed inside={inside} />}
      resetKey={resetKey}
      onError={(error) => {
        report(api, 'render', error);
      }}
    >
      {children}
    </Boundary>
  );
}
