import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';

import { createApi } from './api/client';
import { App } from './app/App';
import { applyNonce } from './app/csp';
// Loaded at start so the page follows a theme chosen in another tab before any switch is shown (R-5.1.4).
import './ui/theme/theme';
// The tokens first, then the base on them, then the screens' styles.
import './ui/theme/tokens.css';
import './ui/theme/base.css';
import './index.css';

// Before the first render: the <style> elements the app's libraries inject carry the page's nonce.
applyNonce();

const root = document.getElementById('root');
if (root) {
  createRoot(root).render(
    <StrictMode>
      <App api={createApi()} />
    </StrictMode>,
  );
}
