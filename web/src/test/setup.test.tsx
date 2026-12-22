import { render, screen } from '@testing-library/react';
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
});
