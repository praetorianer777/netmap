import type { ReactNode } from "react";
import { locationLabel, type Location } from "../api";
import { sites } from "./collapse";

export interface SiteSwitchesProps {
	locations: readonly Location[] | Error | undefined;
	collapsed: ReadonlySet<string>;
	onChange: (collapsed: Set<string>) => void;
}

/** One switch per site; the map shows a site whose switch is on as one node. */
export function SiteSwitches({
	locations,
	collapsed,
	onChange,
}: SiteSwitchesProps) {
	const toggle = (site: string) => {
		const next = new Set(collapsed);
		if (next.has(site)) {
			next.delete(site);
		} else {
			next.add(site);
		}
		onChange(next);
	};

	let body: ReactNode;
	if (locations === undefined) {
		body = <p className="text-sm text-slate-500">Loading sites…</p>;
	} else if (locations instanceof Error) {
		body = (
			<p role="alert" className="text-sm text-red-700">
				The sites could not be loaded: {locations.message}
			</p>
		);
	} else if (sites(locations).length === 0) {
		body = <p className="text-sm text-slate-500">No sites.</p>;
	} else {
		body = sites(locations).map((site) => (
			<label
				key={site.id}
				className="flex cursor-pointer items-center gap-2 text-sm text-slate-700"
			>
				<input
					type="checkbox"
					aria-label={`Collapse site ${locationLabel(site)}`}
					checked={collapsed.has(site.id)}
					onChange={() => toggle(site.id)}
				/>
				{locationLabel(site)}
			</label>
		));
	}

	return (
		<fieldset className="flex flex-col gap-1 p-3">
			<legend className="mb-1 text-sm font-semibold text-slate-800">
				Collapsed sites
			</legend>
			{body}
		</fieldset>
	);
}
