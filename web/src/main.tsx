import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import './index.css';
import { TopologyMap } from './map/TopologyMap';

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <div className="flex h-screen flex-col">
      <header className="border-b border-slate-200 px-4 py-2 font-semibold text-slate-800">netmap</header>
      <main className="flex-1">
        <TopologyMap />
      </main>
    </div>
  </StrictMode>,
);
