import { useState } from "react";
import type { Layer } from "../api";
import { LAYERS } from "./filter";
import { LayerSwitches } from "./LayerSwitches";
import { TopologyMap } from "./TopologyMap";

/** The map with the layer switches beside it; all layers start switched on. */
export function LayeredMap() {
	const [layers, setLayers] = useState<ReadonlySet<Layer>>(
		() => new Set(LAYERS),
	);
	return (
		<div className="flex h-full">
			<aside className="w-44 shrink-0 border-r border-slate-200">
				<LayerSwitches selected={layers} onChange={setLayers} />
			</aside>
			<div className="min-w-0 flex-1">
				<TopologyMap layers={layers} />
			</div>
		</div>
	);
}
