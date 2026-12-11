import type { Graph, Layer } from "../api";

/** The six layers of netmap, from the fibre up to the cloud. */
export const LAYERS: readonly Layer[] = [
	"optical",
	"physical",
	"l2",
	"l3",
	"overlay",
	"cloud",
];

/** Ids of the nodes and links the map shows for a selection of layers. */
export interface Visible {
	nodes: Set<string>;
	links: Set<string>;
}

/**
 * Picks the nodes on the selected layers and the links that are on a selected
 * layer themselves and whose ends are both visible.
 */
export function visibleElements(
	graph: Graph,
	layers: ReadonlySet<Layer>,
): Visible {
	const nodes = new Set(
		graph.nodes.filter((n) => layers.has(n.layer)).map((n) => n.id),
	);
	const links = new Set(
		graph.links
			.filter((l) => layers.has(l.layer) && nodes.has(l.a) && nodes.has(l.b))
			.map((l) => l.id),
	);
	return { nodes, links };
}
