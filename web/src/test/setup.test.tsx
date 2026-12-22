import { getConfig, render, screen } from '@testing-library/react';
import { useEffect, useState } from 'react';

// A component that, like Radix's toast announcer (useNextFrame), updates its state in an animation
// frame after it mounts.
function UpdatesInAFrame() {
  const [framed, setFramed] = useState(false);
  useEffect(() => {
    const id = requestAnimationFrame(() => {
      setFramed(true);
    });
    return () => {
      cancelAnimationFrame(id);
    };
  }, []);
  return <p>{framed ? 'after the frame' : 'before the frame'}</p>;
}

describe('the test setup', () => {
  // Regression: a frame that ran after a test's last act() made React warn, failing whichever test
  // happened to end just after a toast opened (Outreach.test.tsx, under the full suite's load).
  it('runs animation frames inside act, so an update in one never warns', async () => {
    render(<UpdatesInAFrame />);
    await new Promise((resolve) => setTimeout(resolve, 100)); // outside act, past the frame
    expect(screen.getByText('after the frame')).toBeInTheDocument();
  });

  // Regression: with the default 1 s, a findBy after a debounced search timed out under the gate's
  // load (PersonDetail.test.tsx "adds a person who works there", 2026-12-22).
  it('gives findBy and waitFor 5 s', () => {
    expect(getConfig().asyncUtilTimeout).toBe(5000);
  });

  // Regression: with Vitest's default 5 s test limit, as long as the wait, a slow findBy was cut off
  // by the bare test timeout, without Testing Library's message and DOM dump.
  it('lets a test run at least twice as long as one findBy or waitFor waits', ({ task }) => {
    expect(task.timeout).toBeGreaterThanOrEqual(2 * getConfig().asyncUtilTimeout);
  });
});
