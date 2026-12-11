import { useCallback, useEffect, useState } from "react";
import { fetchLocations, type Layer, type Location } from "../api";
import { LAYERS } from "./filter";
import { LayerSwitches } from "./LayerSwitches";
import { SiteSwitches } from "./SiteSwitches";
import { TopologyMap } from "./TopologyMap";

const noLocations: Location[] = [];

/**
 * The map with the layer and site switches beside it; all layers start
 * switched on and no site starts collapsed.
 */
export function LayeredMap() {
	const [layers, setLayers] = useState<ReadonlySet<Layer>>(
		() => new Set(LAYERS),
	);
	const [locations, setLocations] = useState<Location[] | Error>();
	const [collapsed, setCollapsed] = useState<ReadonlySet<string>>(
		() => new Set(),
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

	return (
		<div className="flex h-full">
			<aside className="w-44 shrink-0 border-r border-slate-200">
				<LayerSwitches selected={layers} onChange={setLayers} />
				<SiteSwitches
					locations={locations}
					collapsed={collapsed}
					onChange={setCollapsed}
				/>
			</aside>
			<div className="min-w-0 flex-1">
				<TopologyMap
					layers={layers}
					locations={Array.isArray(locations) ? locations : noLocations}
					collapsedSites={collapsed}
					onExpandSite={expand}
				/>
			</div>
		</div>
	);
}
