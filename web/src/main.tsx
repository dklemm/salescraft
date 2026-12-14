import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';

import { createApi } from './api/client';
import { App } from './app/App';
import './index.css';

const root = document.getElementById('root');
if (root) {
  createRoot(root).render(
    <StrictMode>
      <App api={createApi()} />
    </StrictMode>,
  );
}
