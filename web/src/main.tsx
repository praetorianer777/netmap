import { StrictMode, useState } from 'react';
import { createRoot } from 'react-dom/client';
import './index.css';
import { ImportForm } from './import/ImportForm';
import { LayeredMap } from './map/LayeredMap';

function App() {
  // The map reads the graph once when it mounts, so a confirmed import
  // remounts it to show what the import added.
  const [mapKey, setMapKey] = useState(0);
  return (
    <div className="flex h-screen flex-col">
      <header className="flex items-start gap-4 border-b border-slate-200 px-4 py-2 text-slate-800">
        <span className="font-semibold">netmap</span>
        <details className="ml-auto w-96">
          <summary className="cursor-pointer text-sm">Import</summary>
          <div className="pt-2">
            <ImportForm onConfirmed={() => setMapKey((k) => k + 1)} />
          </div>
        </details>
      </header>
      <main className="flex-1">
        <LayeredMap key={mapKey} />
      </main>
    </div>
  );
}

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <App />
  </StrictMode>,
);
