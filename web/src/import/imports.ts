import type { PendingImport } from "../api";

/** A staged import, the answer of POST /api/v1/imports. */
export type StagedImport = PendingImport;

/** What the user hands over: pasted text or an uploaded file. */
export type ImportInput = { text: string } | { file: File };

/**
 * An error answer of the API. code names errors a program acts on, such as
 * host_needed for an input that does not name its host, or importer_needed
 * for an input that several importers recognise equally well; candidates
 * then names those importers.
 */
export class ApiError extends Error {
	constructor(
		message: string,
		readonly status: number,
		readonly code?: string,
		readonly candidates?: string[],
	) {
		super(message);
		this.name = "ApiError";
	}
}

const url = "/api/v1/imports";

async function apiError(res: Response, what: string): Promise<ApiError> {
	let message = `${what}: ${res.status} ${res.statusText}`;
	let code: string | undefined;
	let candidates: string[] | undefined;
	try {
		const body = (await res.json()) as {
			error?: unknown;
			code?: unknown;
			candidates?: unknown;
		};
		if (typeof body.error === "string") {
			message = body.error;
		}
		if (typeof body.code === "string") {
			code = body.code;
		}
		if (
			Array.isArray(body.candidates) &&
			body.candidates.every((c) => typeof c === "string")
		) {
			candidates = body.candidates;
		}
	} catch {
		// A body that is no JSON leaves the status line as the message.
	}
	return new ApiError(message, res.status, code, candidates);
}

/**
 * Posts an input as a multipart form and returns the staged import. host is
 * sent only when it is not blank, and format, the name of the importer to
 * read the input with, only when given. network, the isolated network every
 * IP address and subnet of the input belongs to, is sent only when it is not
 * blank; the API uses "default" without one. An import whose source is
 * marked for automatic application comes back already applied, with applied
 * set. Throws an ApiError when the API refuses the input.
 */
export async function stageImport(
	input: ImportInput,
	host?: string,
	format?: string,
	network?: string,
): Promise<StagedImport> {
	const form = new FormData();
	if ("file" in input) {
		form.append("file", input.file, input.file.name);
	} else {
		form.append("text", input.text);
	}
	if (host !== undefined && host.trim() !== "") {
		form.append("host", host.trim());
	}
	if (format !== undefined && format !== "") {
		form.append("format", format);
	}
	if (network !== undefined && network.trim() !== "") {
		form.append("network", network.trim());
	}
	const res = await fetch(url, {
		method: "POST",
		headers: { Accept: "application/json" },
		body: form,
	});
	if (res.status !== 201 && res.status !== 200) {
		throw await apiError(res, `POST ${url}`);
	}
	return (await res.json()) as StagedImport;
}

/** Confirms a staged import, which applies it to the graph. */
export async function confirmImport(id: string): Promise<void> {
	const res = await fetch(`${url}/${encodeURIComponent(id)}/confirm`, {
		method: "POST",
	});
	if (res.status !== 204) {
		throw await apiError(res, `POST ${url}/${id}/confirm`);
	}
}

/** Discards a staged import; the graph does not change. */
export async function discardImport(id: string): Promise<void> {
	const res = await fetch(`${url}/${encodeURIComponent(id)}`, {
		method: "DELETE",
	});
	if (res.status !== 204) {
		throw await apiError(res, `DELETE ${url}/${id}`);
	}
}
