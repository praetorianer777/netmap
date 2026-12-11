import { StrictMode, useState } from "react";
import { createRoot } from "react-dom/client";
import "./index.css";
import type { Session } from "./api";
import { SignInGate } from "./auth/SignInGate";
import { DiscoverPanel } from "./discover/DiscoverPanel";
import { LayeredMap } from "./map/LayeredMap";

function App({ session, signOut }: { session: Session; signOut: () => void }) {
	const [discovering, setDiscovering] = useState(false);
	// Remounting the map makes it read the graph again after an import.
	const [mapGeneration, setMapGeneration] = useState(0);
	return (
		<div className="flex h-screen flex-col">
			<header className="flex items-center justify-between border-b border-slate-200 px-4 py-2">
				<span className="font-semibold text-slate-800">netmap</span>
				<span className="flex items-center gap-3 text-sm text-slate-700">
					<button
						type="button"
						aria-expanded={discovering}
						className="rounded border border-slate-400 px-2 py-0.5 text-sm text-slate-700"
						onClick={() => setDiscovering((d) => !d)}
					>
						Discover
					</button>
					{session.signInRequired && (
						<>
							{session.name}
							<button
								type="button"
								className="rounded border border-slate-300 px-2 py-0.5"
								onClick={signOut}
							>
								Sign out
							</button>
						</>
					)}
				</span>
			</header>
			<div className="flex flex-1">
				<main className="flex-1">
					<LayeredMap key={mapGeneration} />
				</main>
				{discovering && (
					<aside className="w-72 overflow-auto border-l border-slate-200">
						<DiscoverPanel onImported={() => setMapGeneration((g) => g + 1)} />
					</aside>
				)}
			</div>
		</div>
	);
}

createRoot(document.getElementById("root")!).render(
	<StrictMode>
		<SignInGate>
			{(session, signOut) => <App session={session} signOut={signOut} />}
		</SignInGate>
	</StrictMode>,
);
