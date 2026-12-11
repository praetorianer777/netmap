import { StrictMode, useState } from "react";
import { createRoot } from "react-dom/client";
import "./index.css";
import { DiscoverPanel } from "./discover/DiscoverPanel";
import { LayeredMap } from "./map/LayeredMap";

function App() {
	const [discovering, setDiscovering] = useState(false);
	// Remounting the map makes it read the graph again after an import.
	const [mapGeneration, setMapGeneration] = useState(0);
	return (
		<div className="flex h-screen flex-col">
			<header className="flex items-center justify-between border-b border-slate-200 px-4 py-2">
				<span className="font-semibold text-slate-800">netmap</span>
				<button
					type="button"
					aria-expanded={discovering}
					className="rounded border border-slate-400 px-2 py-0.5 text-sm text-slate-700"
					onClick={() => setDiscovering((d) => !d)}
				>
					Discover
				</button>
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
		<App />
	</StrictMode>,
);
