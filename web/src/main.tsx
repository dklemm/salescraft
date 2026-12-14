import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';

import { createApi } from './api/client';
import { App } from './app/App';
// Loaded at start so the page follows a theme chosen in another tab before any switch is shown (R-5.1.4).
import './ui/theme/theme';
// The tokens first, then the base on them, then the screens' styles.
import './ui/theme/tokens.css';
import './ui/theme/base.css';
import './index.css';

const root = document.getElementById('root');
if (root) {
  createRoot(root).render(
    <StrictMode>
      <App api={createApi()} />
    </StrictMode>,
  );
}
