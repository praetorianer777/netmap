import { useEffect, useState } from "react";
import {
	fetchElement,
	RemovalRefused,
	removeElement,
	removeRidesOver,
	removeValue,
	type Dependents,
	type GraphLink,
	type GraphNode,
} from "../api";
import type { SelectedElement } from "./TopologyMap";

export interface ElementPanelProps {
	/** The node or link selected on the map, if any. */
	selected: SelectedElement | undefined;
	/** Called after the selected element was removed. */
	onRemoved: () => void;
}

const button =
	"rounded bg-slate-700 px-2 py-0.5 text-sm text-white disabled:opacity-40";
const small =
	"rounded border border-slate-300 px-1 text-xs text-slate-700 disabled:opacity-40";

function message(err: unknown): string {
	return err instanceof Error ? err.message : String(err);
}

/** Something the user can remove, with the words that name it. */
interface Removal {
	label: string;
	run: () => Promise<GraphNode | void>;
}

/**
 * Shows the selected node or link with its values and what it rides over,
 * and lets the user remove each of them or the element itself. Every
 * removal asks for confirmation first. When netmap refuses to remove the
 * element because links or relations still depend on it, the panel names
 * them.
 */
export function ElementPanel({ selected, onRemoved }: ElementPanelProps) {
	const [element, setElement] = useState<GraphNode | GraphLink | Error>();
	const [pending, setPending] = useState<Removal>();
	const [busy, setBusy] = useState(false);
	const [error, setError] = useState<string>();
	const [refused, setRefused] = useState<Dependents>();

	const kind = selected?.kind;
	const id = selected?.id;
	useEffect(() => {
		setElement(undefined);
		setPending(undefined);
		setError(undefined);
		setRefused(undefined);
		if (kind === undefined || id === undefined) return;
		const ctl = new AbortController();
		fetchElement(kind, id, ctl.signal)
			.then(setElement)
			.catch((err: unknown) => {
				if (!ctl.signal.aborted) {
					setElement(err instanceof Error ? err : new Error(String(err)));
				}
			});
		return () => ctl.abort();
	}, [kind, id]);

	if (kind === undefined || id === undefined) {
		return (
			<p className="p-3 text-xs text-slate-500">
				Select a node or link on the map to see and remove its parts.
			</p>
		);
	}
	if (element === undefined) {
		return <p className="p-3 text-xs text-slate-500">Loading {id}…</p>;
	}
	if (element instanceof Error) {
		return (
			<p role="alert" className="p-3 text-xs text-red-700">
				{id} could not be loaded: {element.message}
			</p>
		);
	}

	const ask = (r: Removal) => {
		setPending(r);
		setError(undefined);
		setRefused(undefined);
	};
	const confirm = async () => {
		if (pending === undefined) return;
		setBusy(true);
		try {
			const now = await pending.run();
			setPending(undefined);
			if (now) setElement(now);
			else onRemoved();
		} catch (err) {
			setPending(undefined);
			setError(message(err));
			if (err instanceof RemovalRefused) setRefused(err.dependents);
		} finally {
			setBusy(false);
		}
	};

	return (
		<section
			aria-label={`${kind} ${id}`}
			className="flex flex-col gap-2 p-3 text-sm text-slate-800"
		>
			<h2 className="font-semibold">
				{kind === "node" ? "Node" : "Link"} {id}
			</h2>
			<p className="text-xs text-slate-600">
				{element.type} on {element.layer}
			</p>
			{element.attrs.length > 0 && (
				<ul className="flex flex-col gap-1" aria-label="Values">
					{element.attrs.map((a) => (
						<li
							key={`${a.state} ${a.name}`}
							className="flex items-center justify-between gap-1 text-xs"
						>
							<span>
								{a.name} ({a.state}): {a.value}
							</span>
							<button
								type="button"
								className={small}
								disabled={busy}
								onClick={() =>
									ask({
										label: `the ${a.state} value of ${a.name}`,
										run: () => removeValue(kind, id, a.state, a.name),
									})
								}
							>
								Remove {a.state} {a.name}
							</button>
						</li>
					))}
				</ul>
			)}
			{element.ridesOver.length > 0 && (
				<ul className="flex flex-col gap-1" aria-label="Rides over">
					{element.ridesOver.map((lower) => (
						<li
							key={lower}
							className="flex items-center justify-between gap-1 text-xs"
						>
							<span>rides over {lower}</span>
							<button
								type="button"
								className={small}
								disabled={busy}
								onClick={() =>
									ask({
										label: `that ${id} rides over ${lower}`,
										run: () => removeRidesOver(kind, id, lower),
									})
								}
							>
								Remove rides over {lower}
							</button>
						</li>
					))}
				</ul>
			)}
			<button
				type="button"
				className={button}
				disabled={busy}
				onClick={() =>
					ask({ label: `${kind} ${id}`, run: () => removeElement(kind, id) })
				}
			>
				Remove {kind}
			</button>
			{pending !== undefined && (
				<div
					role="alertdialog"
					aria-label="Confirm removal"
					className="flex flex-col gap-1 rounded border border-amber-300 bg-amber-50 p-2 text-xs"
				>
					<p>Remove {pending.label}? netmap records that you removed it.</p>
					<div className="flex gap-2">
						<button
							type="button"
							className={button}
							disabled={busy}
							onClick={confirm}
						>
							Remove
						</button>
						<button
							type="button"
							className={small}
							disabled={busy}
							onClick={() => setPending(undefined)}
						>
							Cancel
						</button>
					</div>
				</div>
			)}
			{error !== undefined && (
				<div role="alert" className="text-xs text-red-700">
					{refused === undefined ? (
						<p>{error}</p>
					) : (
						<>
							<p>
								{id} cannot be removed while these depend on it; remove them
								first:
							</p>
							<ul className="list-disc pl-4">
								{refused.links.map((l) => (
									<li key={`link ${l}`}>link {l}</li>
								))}
								{refused.ridesOver.map((r) => (
									<li key={`ride ${r.upper} ${r.lower}`}>
										{r.upper} rides over {r.lower}
									</li>
								))}
							</ul>
						</>
					)}
				</div>
			)}
		</section>
	);
}
