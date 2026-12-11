import type { Node, XYPosition } from "@xyflow/react";

/** Node positions by node ID, the shape of GET and PUT /api/v1/positions. */
export type Positions = Record<string, XYPosition>;

const url = "/api/v1/positions";

function isPosition(v: unknown): v is XYPosition {
	if (typeof v !== "object" || v === null) {
		return false;
	}
	const { x, y } = v as Record<string, unknown>;
	return (
		typeof x === "number" &&
		Number.isFinite(x) &&
		typeof y === "number" &&
		Number.isFinite(y)
	);
}

/**
 * Fetches the stored node positions. A map without them is still a map, so
 * a failed request or a malformed answer yields no positions instead of an
 * error, and every node is laid out afresh.
 */
export async function fetchPositions(signal?: AbortSignal): Promise<Positions> {
	try {
		const res = await fetch(url, {
			signal,
			headers: { Accept: "application/json" },
		});
		if (!res.ok) {
			return {};
		}
		const body = (await res.json()) as { positions?: unknown };
		const out: Positions = Object.create(null) as Positions;
		if (typeof body.positions === "object" && body.positions !== null) {
			for (const [id, p] of Object.entries(body.positions)) {
				if (isPosition(p)) {
					out[id] = { x: p.x, y: p.y };
				}
			}
		}
		return out;
	} catch (err) {
		if (signal?.aborted) {
			throw err;
		}
		return {};
	}
}

/** Stores the positions of the given nodes on the server. */
export async function savePositions(
	nodes: readonly Pick<Node, "id" | "position">[],
): Promise<void> {
	if (nodes.length === 0) {
		return;
	}
	const positions: Positions = Object.create(null) as Positions;
	for (const n of nodes) {
		positions[n.id] = { x: n.position.x, y: n.position.y };
	}
	const res = await fetch(url, {
		method: "PUT",
		headers: { "Content-Type": "application/json" },
		body: JSON.stringify({ positions }),
	});
	if (!res.ok) {
		throw new Error(`PUT ${url}: ${res.status} ${res.statusText}`);
	}
}

/**
 * Deletes the stored positions of the nodes ids, or of every node when ids
 * is undefined. An empty ids deletes nothing and sends no request.
 */
export async function deletePositions(ids?: readonly string[]): Promise<void> {
	if (ids?.length === 0) {
		return;
	}
	const query =
		ids === undefined
			? "all=true"
			: ids.map((id) => `node=${encodeURIComponent(id)}`).join("&");
	const res = await fetch(`${url}?${query}`, { method: "DELETE" });
	if (!res.ok) {
		throw new Error(`DELETE ${url}: ${res.status} ${res.statusText}`);
	}
}

/**
 * Moves every node that has a stored position there; the others keep the
 * position the layout gave them.
 */
export function placeStored<N extends Pick<Node, "id" | "position">>(
	nodes: N[],
	stored: Positions,
): N[] {
	return nodes.map((n) =>
		Object.hasOwn(stored, n.id) ? { ...n, position: { ...stored[n.id] } } : n,
	);
}
