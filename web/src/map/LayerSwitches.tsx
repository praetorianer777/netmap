import type { Layer } from "../api";
import { layerColour } from "./ElementNode";
import { LAYERS } from "./filter";

export interface LayerSwitchesProps {
	selected: ReadonlySet<Layer>;
	onChange: (selected: Set<Layer>) => void;
}

/** One switch per layer; the map shows the layers whose switch is on. */
export function LayerSwitches({ selected, onChange }: LayerSwitchesProps) {
	const toggle = (layer: Layer) => {
		const next = new Set(selected);
		if (next.has(layer)) {
			next.delete(layer);
		} else {
			next.add(layer);
		}
		onChange(next);
	};

	return (
		<fieldset className="flex flex-col gap-1 p-3">
			<legend className="mb-1 text-sm font-semibold text-slate-800">
				Layers
			</legend>
			{LAYERS.map((layer) => (
				<label
					key={layer}
					className="flex cursor-pointer items-center gap-2 text-sm text-slate-700"
				>
					<input
						type="checkbox"
						checked={selected.has(layer)}
						onChange={() => toggle(layer)}
					/>
					<span
						className={`inline-block h-3 w-3 rounded-sm border-2 ${layerColour[layer]}`}
						aria-hidden
					/>
					{layer}
				</label>
			))}
		</fieldset>
	);
}
