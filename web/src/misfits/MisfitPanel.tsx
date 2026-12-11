import { useCallback, useEffect, useState, type FormEvent } from "react";
import {
	fetchMisfits,
	fetchTypes,
	setElementType,
	type Misfit,
	type Problem,
	type TypeInfo,
} from "../api";

export interface MisfitPanelProps {
	/**
	 * How often the list is read again, so that it follows type reloads
	 * made on the server.
	 */
	pollMs?: number;
	/** Called after an element was given another type. */
	onChanged?: () => void;
}

const field =
	"rounded border border-slate-300 px-1 py-0.5 text-sm text-slate-800";
const button =
	"rounded bg-slate-700 px-2 py-0.5 text-sm text-white disabled:opacity-40";

function message(err: unknown): string {
	return err instanceof Error ? err.message : String(err);
}

export function problemText(m: Misfit, p: Problem): string {
	switch (p.kind) {
		case "undefined-type":
			return `no ${m.kind} type ${m.type} is defined`;
		case "missing-required":
			return `lacks the required attribute ${p.attribute}`;
		case "undeclared-attribute":
			return `has the attribute ${p.attribute}, which ${m.type} does not declare`;
		case "layer-mismatch":
			return `is on ${m.layer}, but ${m.type} is on ${p.typeLayer}`;
	}
}

function Retype({
	misfit,
	choices,
	onDone,
}: {
	misfit: Misfit;
	choices: TypeInfo[];
	onDone: () => void;
}) {
	const [type, setType] = useState("");
	const [busy, setBusy] = useState(false);
	const [error, setError] = useState<string>();
	const submit = async (e: FormEvent) => {
		e.preventDefault();
		setBusy(true);
		setError(undefined);
		try {
			await setElementType(misfit.kind, misfit.id, type);
			onDone();
		} catch (err) {
			setError(message(err));
		} finally {
			setBusy(false);
		}
	};
	return (
		<form
			aria-label={`Give ${misfit.id} another type`}
			className="flex flex-wrap items-center gap-2 pt-1"
			onSubmit={submit}
		>
			<select
				aria-label={`New type for ${misfit.id}`}
				className={field}
				value={type}
				onChange={(e) => setType(e.target.value)}
			>
				<option value="">
					Choose a {misfit.kind} type on {misfit.layer}
				</option>
				{choices.map((t) => (
					<option key={t.name} value={t.name}>
						{t.name}
					</option>
				))}
			</select>
			<button type="submit" className={button} disabled={busy || type === ""}>
				Give type
			</button>
			{error && (
				<p role="alert" className="w-full text-sm text-red-700">
					{error}
				</p>
			)}
		</form>
	);
}

/**
 * Lists the nodes and links that no longer fit their types, with what is
 * wrong with each, and lets a person give such an element another type of
 * its kind and layer. It shows nothing while every element fits.
 */
export function MisfitPanel({ pollMs = 5000, onChanged }: MisfitPanelProps) {
	const [misfits, setMisfits] = useState<Misfit[]>([]);
	const [types, setTypes] = useState<TypeInfo[]>([]);
	const [error, setError] = useState<string>();

	const load = useCallback(async (signal?: AbortSignal) => {
		try {
			const [m, t] = await Promise.all([
				fetchMisfits(signal),
				fetchTypes(signal),
			]);
			setMisfits(m);
			setTypes([...t.nodeTypes, ...t.linkTypes]);
			setError(undefined);
		} catch (err) {
			if (!signal?.aborted) setError(message(err));
		}
	}, []);

	useEffect(() => {
		const ctl = new AbortController();
		void load(ctl.signal);
		const timer = setInterval(() => void load(ctl.signal), pollMs);
		return () => {
			clearInterval(timer);
			ctl.abort();
		};
	}, [load, pollMs]);

	if (misfits.length === 0 && error === undefined) return null;
	return (
		<details className="text-slate-800">
			<summary className="cursor-pointer text-sm text-amber-800">
				{misfits.length === 1
					? "1 element does not fit its type"
					: `${misfits.length} elements do not fit their types`}
			</summary>
			{error && (
				<p role="alert" className="text-sm text-red-700">
					{error}
				</p>
			)}
			<ul
				aria-label="Elements that do not fit their types"
				className="space-y-2 pt-2"
			>
				{misfits.map((m) => (
					<li key={`${m.kind}:${m.id}`} className="text-sm">
						<span className="font-medium">
							{m.kind} {m.id}
						</span>{" "}
						({m.type}, {m.layer})
						<ul className="list-disc pl-5">
							{m.problems.map((p) => (
								<li key={`${p.kind}:${p.attribute ?? ""}`}>
									{problemText(m, p)}
								</li>
							))}
						</ul>
						<Retype
							misfit={m}
							choices={types.filter(
								(t) => t.kind === m.kind && t.layer === m.layer,
							)}
							onDone={() => {
								void load();
								onChanged?.();
							}}
						/>
					</li>
				))}
			</ul>
		</details>
	);
}
