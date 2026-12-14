import { screen, waitFor } from '@testing-library/react';

import { fakeServer, json } from '../test/fakeApi';
import { renderWith } from '../test/render';
import { ErrorBoundary } from './ErrorBoundary';

function Broken(): never {
  throw new TypeError('x is undefined');
}

describe('ErrorBoundary', () => {
  it('shows the general error for a page that fails to render, and reports it', async () => {
    // React logs the error it caught; that one log is expected here.
    const logged = vi.spyOn(console, 'error').mockImplementation(() => undefined);
    const s = fakeServer({ 'POST /v1/client-errors': json(204) });
    renderWith(
      <ErrorBoundary>
        <Broken />
      </ErrorBoundary>,
      s.api,
      { path: '/members' },
    );
    expect(screen.getByRole('alert')).toHaveTextContent('Something went wrong. Please try again.');
    await waitFor(() => {
      expect(s.to('POST /v1/client-errors').map((r) => r.body)).toEqual([
        { kind: 'render', name: 'TypeError', message: 'x is undefined', path: '/members' },
      ]);
    });
    expect(logged).toHaveBeenCalled();
  });

  it('renders its children when they render', () => {
    renderWith(
      <ErrorBoundary>
        <p>fine</p>
      </ErrorBoundary>,
      fakeServer().api,
    );
    expect(screen.getByText('fine')).toBeInTheDocument();
  });
});
