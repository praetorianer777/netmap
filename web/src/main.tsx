import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import './index.css';
import { SignInGate } from './auth/SignInGate';
import { LayeredMap } from './map/LayeredMap';

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <SignInGate>
      {(session, signOut) => (
        <div className="flex h-screen flex-col">
          <header className="flex items-center justify-between border-b border-slate-200 px-4 py-2 text-slate-800">
            <span className="font-semibold">netmap</span>
            {session.signInRequired && (
              <span className="flex items-center gap-3 text-sm">
                {session.name}
                <button type="button" className="rounded border border-slate-300 px-2 py-0.5" onClick={signOut}>
                  Sign out
                </button>
              </span>
            )}
          </header>
          <main className="flex-1">
            <LayeredMap />
          </main>
        </div>
      )}
    </SignInGate>
  </StrictMode>,
);
