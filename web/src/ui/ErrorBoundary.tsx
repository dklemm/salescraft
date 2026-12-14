import { Component, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { useApi } from '../api/context';
import { report } from '../api/report';

interface BoundaryProps {
  onError: (error: unknown) => void;
  fallback: ReactNode;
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

  override render() {
    return this.state.failed ? this.props.fallback : this.props.children;
  }
}

function Failed() {
  const { t } = useTranslation('common');
  return (
    <main className="auth">
      <p role="alert" className="error">
        {t('errors.generic')}
      </p>
    </main>
  );
}

/**
 * A page that fails to render shows the general error, not an empty screen, and the failure is
 * reported (POST /v1/client-errors). Give it a key that changes with the page, so the next page renders
 * again.
 */
export function ErrorBoundary({ children }: { children: ReactNode }) {
  const api = useApi();
  return (
    <Boundary
      fallback={<Failed />}
      onError={(error) => {
        report(api, 'render', error);
      }}
    >
      {children}
    </Boundary>
  );
}
