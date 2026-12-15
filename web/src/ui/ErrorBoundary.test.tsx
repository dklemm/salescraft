import { act, screen, waitFor } from '@testing-library/react';
import { useState } from 'react';

import { ApiError, networkError } from '../api/client';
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

  it('renders its children again once its resetKey changes, and adds no landmark inside a page', async () => {
    const logged = vi.spyOn(console, 'error').mockImplementation(() => undefined);
    const s = fakeServer({ 'POST /v1/client-errors': json(204) });
    function Harness() {
      const [state, setState] = useState({ resetKey: '/a', broken: true });
      return (
        <>
          <button
            onClick={() => {
              setState({ resetKey: state.resetKey, broken: false });
            }}
          >
            Mended
          </button>
          <button
            onClick={() => {
              setState({ resetKey: '/b', broken: false });
            }}
          >
            Next page
          </button>
          <main>
            <ErrorBoundary resetKey={state.resetKey} inside>
              {state.broken ? <Broken /> : <p>fine</p>}
            </ErrorBoundary>
          </main>
        </>
      );
    }
    const press = (name: string) => {
      act(() => {
        screen.getByRole('button', { name }).click();
      });
    };
    renderWith(<Harness />, s.api);
    expect(screen.getByRole('alert')).toBeInTheDocument();
    expect(screen.getAllByRole('main')).toHaveLength(1);
    // The same key keeps the error: what failed is not tried again.
    press('Mended');
    expect(screen.getByRole('alert')).toBeInTheDocument();
    press('Next page');
    expect(screen.getByText('fine')).toBeInTheDocument();
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    await waitFor(() => {
      expect(s.to('POST /v1/client-errors')).toHaveLength(1);
    });
    expect(logged).toHaveBeenCalled();
  });

  // A failed request that reaches the boundary (a page's chunk that could not be loaded, app/lazy.tsx)
  // is handled as a failed request is (api/queries.ts): its own message, and a report only when no
  // server log has seen it (task design-system/13).
  it.each([
    [
      'no answer at all',
      networkError(),
      "We can't reach the server. Check your connection and try again.",
      [],
    ],
    [
      'an answer that was no answer of the API',
      networkError(502),
      "We can't reach the server. Check your connection and try again.",
      [{ kind: 'network', name: 'ApiError', message: '502 network', status: 502, path: '/deals' }],
    ],
    [
      'a problem the server logged',
      new ApiError(500, 'internal', 't-9'),
      'Something went wrong. Please try again. Reference: t-9',
      [],
    ],
  ])('shows a failed request as such: %s', async (_, error, text, reports) => {
    const logged = vi.spyOn(console, 'error').mockImplementation(() => undefined);
    const s = fakeServer({ 'POST /v1/client-errors': json(204) });
    function Failing(): never {
      throw error;
    }
    renderWith(
      <ErrorBoundary inside>
        <Failing />
      </ErrorBoundary>,
      s.api,
      { path: '/deals' },
    );
    expect(screen.getByRole('alert')).toHaveTextContent(text);
    // A request sent after the boundary caught the error, through the same client: once the fake server
    // has it, a report the boundary sent would have arrived too (waiting for an empty list would pass
    // before any report could arrive; review web-ui#1).
    await s.api.GET('/v1/auth/me');
    expect(s.to('GET /v1/auth/me')).toHaveLength(1);
    expect(s.to('POST /v1/client-errors').map((r) => r.body)).toEqual(reports);
    expect(logged).toHaveBeenCalled();
  });
});
