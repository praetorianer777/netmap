import { useCallback, useEffect, useState } from "react";
import {
	fetchLocations,
	type GraphNode,
	type Layer,
	type Location,
} from "../api";
import { LAYERS } from "./filter";
import { LayerSwitches } from "./LayerSwitches";
import { LocationPanel } from "./LocationPanel";
import { SiteSwitches } from "./SiteSwitches";
import { TopologyMap } from "./TopologyMap";

const noLocations: Location[] = [];

/**
 * The map with the layer and site switches and the location panel beside
 * it; all layers start switched on and no site starts collapsed. Locations
 * created and nodes placed in the panel show on the map at once. With every
 * layer switched off, a message takes the map's place; the map stays
 * mounted so it keeps its state.
 */
export function LayeredMap() {
	const [layers, setLayers] = useState<ReadonlySet<Layer>>(
		() => new Set(LAYERS),
	);
	const [locations, setLocations] = useState<Location[] | Error>();
	const [collapsed, setCollapsed] = useState<ReadonlySet<string>>(
		() => new Set(),
	);
	const [selected, setSelected] = useState<string>();
	const [placements, setPlacements] = useState<ReadonlyMap<string, string>>(
		() => new Map(),
	);

	useEffect(() => {
		const ctl = new AbortController();
		fetchLocations(ctl.signal)
			.then(setLocations)
			.catch((err: unknown) => {
				if (!ctl.signal.aborted) {
					setLocations(err instanceof Error ? err : new Error(String(err)));
				}
			});
		return () => ctl.abort();
	}, []);

	const expand = useCallback(
		(site: string) =>
			setCollapsed((prev) => {
				const next = new Set(prev);
				next.delete(site);
				return next;
			}),
		[],
	);

	const created = useCallback(
		(loc: Location) =>
			setLocations((prev) => (Array.isArray(prev) ? [...prev, loc] : [loc])),
		[],
	);
	const placed = useCallback(
		(n: GraphNode) =>
			setPlacements((prev) =>
				n.location === undefined ? prev : new Map(prev).set(n.id, n.location),
			),
		[],
	);

	return (
		<div className="flex h-full">
			<aside className="w-56 shrink-0 overflow-y-auto border-r border-slate-200">
				<LayerSwitches selected={layers} onChange={setLayers} />
				<SiteSwitches
					locations={locations}
					collapsed={collapsed}
					onChange={setCollapsed}
				/>
				{Array.isArray(locations) && (
					<LocationPanel
						locations={locations}
						selectedNode={selected}
						onCreated={created}
						onPlaced={placed}
					/>
				)}
			</aside>
			{layers.size === 0 && (
				<p
					role="status"
					className="flex min-w-0 flex-1 items-center justify-center p-4 text-slate-500"
				>
					No layer is selected. Switch on a layer to see the map.
				</p>
			)}
			<div className="min-w-0 flex-1" hidden={layers.size === 0}>
				<TopologyMap
					layers={layers}
					locations={Array.isArray(locations) ? locations : noLocations}
					collapsedSites={collapsed}
					onExpandSite={expand}
					placements={placements}
					onSelectNode={setSelected}
				/>
			</div>
		</div>
	);
}
