import { useState, type FormEvent } from "react";
import {
	createLocation,
	LEVELS,
	locationLabel,
	placeNode,
	type GraphNode,
	type Level,
	type Location,
} from "../api";

export interface LocationPanelProps {
	locations: readonly Location[];
	/** The node selected on the map, if any. */
	selectedNode: string | undefined;
	onCreated: (location: Location) => void;
	onPlaced: (node: GraphNode) => void;
}

const field =
	"w-full rounded border border-slate-300 px-1 py-0.5 text-sm text-slate-800";
const button =
	"rounded bg-slate-700 px-2 py-0.5 text-sm text-white disabled:opacity-40";

function parentLevel(level: Level): Level | undefined {
	const i = LEVELS.indexOf(level);
	return i > 0 ? LEVELS[i - 1] : undefined;
}

function message(err: unknown): string {
	return err instanceof Error ? err.message : String(err);
}

/**
 * Creates locations and places the selected node in one. A new location
 * needs a name and a level and, below region, a parent one level above it,
 * so the parent list offers only those.
 */
export function LocationPanel({
	locations,
	selectedNode,
	onCreated,
	onPlaced,
}: LocationPanelProps) {
	const [name, setName] = useState("");
	const [level, setLevel] = useState<Level>("site");
	const [parent, setParent] = useState("");
	const [createError, setCreateError] = useState<string>();
	const [target, setTarget] = useState("");
	const [placeError, setPlaceError] = useState<string>();
	const [busy, setBusy] = useState(false);

	const above = parentLevel(level);
	const parents = locations.filter((l) => l.level === above);
	const chosenParent = parents.some((l) => l.id === parent)
		? parent
		: (parents[0]?.id ?? "");
	const canCreate =
		name.trim() !== "" && !busy && (above === undefined || chosenParent !== "");
	const chosenTarget = locations.some((l) => l.id === target)
		? target
		: (locations[0]?.id ?? "");

	const create = async (e: FormEvent) => {
		e.preventDefault();
		setBusy(true);
		setCreateError(undefined);
		try {
			const loc = await createLocation(
				name.trim(),
				level,
				above === undefined ? undefined : chosenParent,
			);
			setName("");
			onCreated(loc);
		} catch (err) {
			setCreateError(message(err));
		} finally {
			setBusy(false);
		}
	};

	const place = async (e: FormEvent) => {
		e.preventDefault();
		if (selectedNode === undefined) return;
		setBusy(true);
		setPlaceError(undefined);
		try {
			onPlaced(await placeNode(selectedNode, chosenTarget));
		} catch (err) {
			setPlaceError(message(err));
		} finally {
			setBusy(false);
		}
	};

	return (
		<div className="flex flex-col gap-3 p-3">
			<form
				aria-label="New location"
				className="flex flex-col gap-1"
				onSubmit={create}
			>
				<h2 className="text-sm font-semibold text-slate-800">New location</h2>
				<label className="text-xs text-slate-600">
					Name
					<input
						className={field}
						value={name}
						onChange={(e) => setName(e.target.value)}
					/>
				</label>
				<label className="text-xs text-slate-600">
					Level
					<select
						className={field}
						value={level}
						onChange={(e) => setLevel(e.target.value as Level)}
					>
						{LEVELS.map((l) => (
							<option key={l} value={l}>
								{l}
							</option>
						))}
					</select>
				</label>
				{above !== undefined && (
					<label className="text-xs text-slate-600">
						Parent ({above})
						<select
							className={field}
							value={chosenParent}
							onChange={(e) => setParent(e.target.value)}
						>
							{parents.map((l) => (
								<option key={l.id} value={l.id}>
									{locationLabel(l)}
								</option>
							))}
						</select>
					</label>
				)}
				{above !== undefined && parents.length === 0 && (
					<p className="text-xs text-slate-500">
						Create a {above} first: a {level} belongs in one.
					</p>
				)}
				<button type="submit" className={button} disabled={!canCreate}>
					Create
				</button>
				{createError !== undefined && (
					<p role="alert" className="text-xs text-red-700">
						{createError}
					</p>
				)}
			</form>

			<form
				aria-label="Place node"
				className="flex flex-col gap-1"
				onSubmit={place}
			>
				<h2 className="text-sm font-semibold text-slate-800">Place node</h2>
				{selectedNode === undefined ? (
					<p className="text-xs text-slate-500">Select a node on the map.</p>
				) : locations.length === 0 ? (
					<p className="text-xs text-slate-500">Create a location first.</p>
				) : (
					<>
						<label className="text-xs text-slate-600">
							Put {selectedNode} in
							<select
								className={field}
								value={chosenTarget}
								onChange={(e) => setTarget(e.target.value)}
							>
								{locations.map((l) => (
									<option key={l.id} value={l.id}>
										{locationLabel(l)} ({l.level})
									</option>
								))}
							</select>
						</label>
						<button type="submit" className={button} disabled={busy}>
							Place
						</button>
					</>
				)}
				{placeError !== undefined && (
					<p role="alert" className="text-xs text-red-700">
						{placeError}
					</p>
				)}
			</form>
		</div>
	);
}
