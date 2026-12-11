import { useEffect, useState, type FormEvent } from "react";
import {
	cancelDiscovery,
	confirmImport,
	discardImport,
	fetchDiscovery,
	fetchImport,
	startDiscovery,
	type Discovery,
	type PendingImport,
} from "../api";

export interface DiscoverPanelProps {
	/** How often a running discovery is asked for its progress. */
	pollMs?: number;
	/** Called after the staged import was confirmed into the graph. */
	onImported?: () => void;
}

const field =
	"w-full rounded border border-slate-300 px-1 py-0.5 text-sm text-slate-800";
const button =
	"rounded bg-slate-700 px-2 py-0.5 text-sm text-white disabled:opacity-40";
const secondary =
	"rounded border border-slate-400 px-2 py-0.5 text-sm text-slate-700 disabled:opacity-40";

function message(err: unknown): string {
	return err instanceof Error ? err.message : String(err);
}

function seedList(text: string): string[] {
	return text
		.split(/[\s,]+/)
		.map((s) => s.trim())
		.filter((s) => s !== "");
}

/**
 * Starts an SNMP LLDP discovery from seed addresses, shows its progress and
 * the devices it could not poll while it runs, and lets a person review the
 * import it staged and confirm or discard it. The community is sent once
 * with the start and forgotten by the panel right after.
 */
export function DiscoverPanel({
	pollMs = 1000,
	onImported,
}: DiscoverPanelProps) {
	const [seeds, setSeeds] = useState("");
	const [community, setCommunity] = useState("");
	const [run, setRun] = useState<Discovery>();
	const [review, setReview] = useState<PendingImport>();
	const [outcome, setOutcome] = useState<string>();
	const [error, setError] = useState<string>();
	const [busy, setBusy] = useState(false);

	const running = run?.state === "running";
	const runId = run?.id;

	useEffect(() => {
		if (!running || runId === undefined) return;
		const ctl = new AbortController();
		const timer = setInterval(() => {
			fetchDiscovery(runId, ctl.signal).then(setRun, (err: unknown) => {
				if (!ctl.signal.aborted) setError(message(err));
			});
		}, pollMs);
		return () => {
			clearInterval(timer);
			ctl.abort();
		};
	}, [running, runId, pollMs]);

	const start = async (e: FormEvent) => {
		e.preventDefault();
		setBusy(true);
		setError(undefined);
		setReview(undefined);
		setOutcome(undefined);
		try {
			setRun(await startDiscovery(seedList(seeds), community));
			setCommunity("");
		} catch (err) {
			setError(message(err));
		} finally {
			setBusy(false);
		}
	};

	const step = async (action: () => Promise<void>) => {
		setBusy(true);
		setError(undefined);
		try {
			await action();
		} catch (err) {
			setError(message(err));
		} finally {
			setBusy(false);
		}
	};

	const cancel = () =>
		step(async () => {
			if (runId !== undefined) setRun(await cancelDiscovery(runId));
		});
	const open = () =>
		step(async () => {
			if (run?.import !== undefined) setReview(await fetchImport(run.import));
		});
	const confirm = () =>
		step(async () => {
			if (review === undefined) return;
			await confirmImport(review.id);
			setReview(undefined);
			setRun(undefined);
			setOutcome("The discovered devices are now in the graph.");
			onImported?.();
		});
	const discard = () =>
		step(async () => {
			if (review === undefined) return;
			await discardImport(review.id);
			setReview(undefined);
			setRun(undefined);
			setOutcome("The discovery result was discarded; the graph is unchanged.");
		});

	const canStart =
		!busy && !running && seedList(seeds).length > 0 && community !== "";

	return (
		<div className="flex flex-col gap-3 p-3">
			<form
				aria-label="Discover"
				className="flex flex-col gap-1"
				onSubmit={start}
			>
				<h2 className="text-sm font-semibold text-slate-800">
					Discover the network
				</h2>
				<label className="text-xs text-slate-600">
					Seed addresses
					<input
						className={field}
						value={seeds}
						placeholder="10.0.0.1, core-1.example.net"
						onChange={(e) => setSeeds(e.target.value)}
					/>
				</label>
				<label className="text-xs text-slate-600">
					SNMP v2c community
					<input
						className={field}
						type="password"
						autoComplete="off"
						value={community}
						onChange={(e) => setCommunity(e.target.value)}
					/>
				</label>
				<button type="submit" className={button} disabled={!canStart}>
					Start discovery
				</button>
			</form>

			{run !== undefined && (
				<section
					aria-label="Discovery progress"
					className="flex flex-col gap-1 text-xs text-slate-700"
				>
					<p role="status">
						{run.state === "running" && "Running: "}
						{run.state === "done" && "Done: "}
						{run.state === "failed" &&
							(run.reason === "nothing-found" ? "Found nothing: " : "Failed: ")}
						{run.state === "cancelled" && "Cancelled: "}
						{run.devicesVisited} of {run.devicesTotal} devices visited
					</p>
					{run.error !== undefined && (
						<p className="text-red-700">{run.error}</p>
					)}
					{run.errors.length > 0 && (
						<ul aria-label="Device errors" className="text-red-700">
							{run.errors.map((e) => (
								<li key={e.address}>
									{e.address}: {e.error}
								</li>
							))}
						</ul>
					)}
					{running && (
						<button
							type="button"
							className={secondary}
							disabled={busy}
							onClick={cancel}
						>
							Cancel
						</button>
					)}
					{run.import !== undefined && review === undefined && (
						<button
							type="button"
							className={button}
							disabled={busy}
							onClick={open}
						>
							Review import
						</button>
					)}
				</section>
			)}

			{review !== undefined && (
				<section
					aria-label="Import preview"
					className="flex flex-col gap-1 text-xs text-slate-700"
				>
					<h2 className="text-sm font-semibold text-slate-800">
						What the import changes
					</h2>
					<p>
						{review.preview.nodes.length} nodes and{" "}
						{review.preview.links.length} links to add or change.
					</p>
					<ul className="max-h-48 overflow-auto">
						{[...review.preview.nodes, ...review.preview.links].map((el) => (
							<li key={el.id}>
								{el.action} {el.type} {el.id}
							</li>
						))}
					</ul>
					<div className="flex gap-2">
						<button
							type="button"
							className={button}
							disabled={busy}
							onClick={confirm}
						>
							Confirm import
						</button>
						<button
							type="button"
							className={secondary}
							disabled={busy}
							onClick={discard}
						>
							Discard
						</button>
					</div>
				</section>
			)}

			{outcome !== undefined && (
				<p role="status" className="text-xs text-slate-700">
					{outcome}
				</p>
			)}
			{error !== undefined && (
				<p role="alert" className="text-xs text-red-700">
					{error}
				</p>
			)}
		</div>
	);
}
