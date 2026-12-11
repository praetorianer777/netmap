import { StrictMode, useState } from "react";
import { createRoot } from "react-dom/client";
import "./index.css";
import type { Session } from "./api";
import { SignInGate } from "./auth/SignInGate";
import { DiscoverPanel } from "./discover/DiscoverPanel";
import { ImportForm } from "./import/ImportForm";
import { LayeredMap } from "./map/LayeredMap";
import { MisfitPanel } from "./misfits/MisfitPanel";

function App({ session, signOut }: { session: Session; signOut: () => void }) {
	const [discovering, setDiscovering] = useState(false);
	// Remounting the map makes it read the graph again after an import.
	const [mapGeneration, setMapGeneration] = useState(0);
	const reloadMap = () => setMapGeneration((g) => g + 1);
	return (
		<div className="flex h-screen flex-col">
			<header className="flex items-start gap-4 border-b border-slate-200 px-4 py-2">
				<span className="font-semibold text-slate-800">netmap</span>
				<MisfitPanel onChanged={reloadMap} />
				<details className="ml-auto w-96 text-slate-800">
					<summary className="cursor-pointer text-sm">Import</summary>
					<div className="pt-2">
						<ImportForm onConfirmed={reloadMap} />
					</div>
				</details>
				<button
					type="button"
					aria-expanded={discovering}
					className="rounded border border-slate-400 px-2 py-0.5 text-sm text-slate-700"
					onClick={() => setDiscovering((d) => !d)}
				>
					Discover
				</button>
				{session.signInRequired && (
					<span className="flex items-center gap-3 text-sm text-slate-700">
						{session.name}
						<button
							type="button"
							className="rounded border border-slate-300 px-2 py-0.5"
							onClick={signOut}
						>
							Sign out
						</button>
					</span>
				)}
			</header>
			<div className="flex flex-1">
				<main className="flex-1">
					<LayeredMap key={mapGeneration} />
				</main>
				{discovering && (
					<aside className="w-72 overflow-auto border-l border-slate-200">
						<DiscoverPanel onImported={reloadMap} />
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
