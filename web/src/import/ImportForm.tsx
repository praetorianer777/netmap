import { type FormEvent, useId, useRef, useState } from "react";
import {
	ApiError,
	confirmImport,
	discardImport,
	type ImportInput,
	type StagedImport,
	stageImport,
} from "./imports";
import { ImportPreview } from "./ImportPreview";

interface Props {
	/** Called after a staged import was confirmed and the graph changed. */
	onConfirmed?: () => void;
}

/**
 * Takes pasted text or an uploaded file, stages it as a pending import,
 * lists every change its preview holds and lets the user confirm or discard
 * it; the graph changes only on Confirm. When the API answers that the input
 * does not name its host, the form asks for the host's name and posts the
 * input again with it. When several importers recognise the input equally
 * well, the form names them all and posts the input again with the one the
 * user chooses. An optional network field names the isolated network, such
 * as a site or customer, that the input's addresses belong to.
 */
export function ImportForm({ onConfirmed }: Props) {
	const ids = useId();
	const [text, setText] = useState("");
	const [file, setFile] = useState<File>();
	const [askHost, setAskHost] = useState(false);
	const [host, setHost] = useState("");
	const [network, setNetwork] = useState("");
	const [candidates, setCandidates] = useState<string[]>([]);
	const [format, setFormat] = useState("");
	const [staged, setStaged] = useState<StagedImport>();
	const [error, setError] = useState<string>();
	const [busy, setBusy] = useState(false);
	const fileRef = useRef<HTMLInputElement>(null);
	const hostRef = useRef<HTMLInputElement>(null);
	const formatRef = useRef<HTMLFieldSetElement>(null);

	const reset = () => {
		setText("");
		setFile(undefined);
		setAskHost(false);
		setHost("");
		setNetwork("");
		setCandidates([]);
		setFormat("");
		setStaged(undefined);
		if (fileRef.current) {
			fileRef.current.value = "";
		}
	};

	const submit = async (e: FormEvent) => {
		e.preventDefault();
		const input: ImportInput | undefined = file
			? { file }
			: text.trim() !== ""
				? { text }
				: undefined;
		if (!input) {
			setError("Paste an input or choose a file.");
			return;
		}
		if (candidates.length > 0 && format === "") {
			setError("Choose the importer that reads this input.");
			formatRef.current?.querySelector("input")?.focus();
			return;
		}
		if (askHost && host.trim() === "") {
			setError("Enter the name of the host this input describes.");
			hostRef.current?.focus();
			return;
		}
		setBusy(true);
		setError(undefined);
		try {
			const result = await stageImport(
				input,
				askHost ? host : undefined,
				format,
				network,
			);
			if (result.applied) {
				reset();
				onConfirmed?.();
			} else {
				setStaged(result);
			}
		} catch (err) {
			if (
				err instanceof ApiError &&
				err.code === "importer_needed" &&
				err.candidates !== undefined &&
				err.candidates.length > 0
			) {
				setCandidates(err.candidates);
				setFormat("");
				setError(
					`Several importers recognise this input equally well: ${err.candidates.join(", ")}. Choose one and import again.`,
				);
				queueMicrotask(() =>
					formatRef.current?.querySelector("input")?.focus(),
				);
			} else if (err instanceof ApiError && err.code === "host_needed") {
				setAskHost(true);
				setError(
					"This input does not name its host. Enter the host's name and import again.",
				);
				queueMicrotask(() => hostRef.current?.focus());
			} else {
				setError(err instanceof Error ? err.message : String(err));
			}
		} finally {
			setBusy(false);
		}
	};

	const settle = async (confirm: boolean) => {
		if (!staged) {
			return;
		}
		setBusy(true);
		setError(undefined);
		try {
			if (confirm) {
				await confirmImport(staged.id);
			} else {
				await discardImport(staged.id);
			}
			reset();
			if (confirm) {
				onConfirmed?.();
			}
		} catch (err) {
			setError(err instanceof Error ? err.message : String(err));
		} finally {
			setBusy(false);
		}
	};

	if (staged) {
		const { nodes, links } = staged.preview;
		return (
			<section
				aria-label="Import preview"
				className="flex flex-col gap-2 text-sm"
			>
				<p>
					Read by {staged.importer} from {staged.source}: {nodes.length} node
					{nodes.length === 1 ? "" : "s"} and {links.length} link
					{links.length === 1 ? "" : "s"} to add, change or remove. Nothing
					changes until you confirm.
				</p>
				<ImportPreview preview={staged.preview} />
				{error && (
					<p role="alert" className="text-red-700">
						{error}
					</p>
				)}
				<div className="flex gap-2">
					<button
						type="button"
						disabled={busy}
						onClick={() => void settle(true)}
						className="rounded bg-slate-800 px-3 py-1 text-white disabled:opacity-50"
					>
						Confirm
					</button>
					<button
						type="button"
						disabled={busy}
						onClick={() => void settle(false)}
						className="rounded border border-slate-300 px-3 py-1 disabled:opacity-50"
					>
						Discard
					</button>
				</div>
			</section>
		);
	}

	return (
		<form
			aria-label="Import"
			onSubmit={(e) => void submit(e)}
			className="flex flex-col gap-2 text-sm"
		>
			<label htmlFor={`${ids}-text`}>Paste an input</label>
			<textarea
				id={`${ids}-text`}
				value={text}
				onChange={(e) => setText(e.target.value)}
				disabled={file !== undefined}
				rows={6}
				className="rounded border border-slate-300 p-1 font-mono"
			/>
			<label htmlFor={`${ids}-file`}>or upload a file</label>
			<input
				id={`${ids}-file`}
				ref={fileRef}
				type="file"
				onChange={(e) => setFile(e.target.files?.[0])}
			/>
			<label htmlFor={`${ids}-network`}>Network (optional)</label>
			<input
				id={`${ids}-network`}
				value={network}
				onChange={(e) => setNetwork(e.target.value)}
				placeholder="default"
				className="rounded border border-slate-300 p-1"
			/>
			{candidates.length > 0 && (
				<fieldset ref={formatRef} className="flex flex-col gap-1">
					<legend>Importer</legend>
					{candidates.map((name) => (
						<label key={name} className="flex items-center gap-1">
							<input
								type="radio"
								name={`${ids}-format`}
								value={name}
								checked={format === name}
								onChange={() => setFormat(name)}
							/>
							{name}
						</label>
					))}
				</fieldset>
			)}
			{askHost && (
				<>
					<label htmlFor={`${ids}-host`}>Host name</label>
					<input
						id={`${ids}-host`}
						ref={hostRef}
						value={host}
						onChange={(e) => setHost(e.target.value)}
						placeholder="web01"
						className="rounded border border-slate-300 p-1"
					/>
				</>
			)}
			{error && (
				<p role="alert" className="text-red-700">
					{error}
				</p>
			)}
			<button
				type="submit"
				disabled={busy}
				className="self-start rounded bg-slate-800 px-3 py-1 text-white disabled:opacity-50"
			>
				Import
			</button>
		</form>
	);
}
