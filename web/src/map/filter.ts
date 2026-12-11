import type { Graph, Layer } from "../api";
import type { ElementNode } from "./layout";

/** The six layers of netmap, from the fibre up to the cloud. */
export const LAYERS: readonly Layer[] = [
	"optical",
	"physical",
	"l2",
	"l3",
	"overlay",
	"cloud",
];

/**
 * Ids of the nodes and links the map shows for a selection of layers. Muted
 * nodes sit on a hidden layer but end a visible link, so the map draws them
 * faintly instead of leaving the link dangling; they are not in `nodes`.
 */
export interface Visible {
	nodes: Set<string>;
	links: Set<string>;
	muted: Set<string>;
}

/**
 * Picks the nodes on the selected layers, the links on a selected layer and,
 * as muted, the ends of those links that are on a layer that is off.
 */
export function visibleElements(
	graph: Graph,
	layers: ReadonlySet<Layer>,
): Visible {
	const known = new Set(graph.nodes.map((n) => n.id));
	const nodes = new Set(
		graph.nodes.filter((n) => layers.has(n.layer)).map((n) => n.id),
	);
	const links = new Set<string>();
	const muted = new Set<string>();
	for (const l of graph.links) {
		if (!layers.has(l.layer) || !known.has(l.a) || !known.has(l.b)) continue;
		links.add(l.id);
		for (const end of [l.a, l.b]) {
			if (!nodes.has(end)) muted.add(end);
		}
	}
	return { nodes, links, muted };
}

/** The node as the map draws it for the visible elements. */
export function showNode(node: ElementNode, visible: Visible): ElementNode {
	const muted = visible.muted.has(node.id);
	const mark = { "data-muted": String(muted) };
	return {
		...node,
		hidden: !muted && !visible.nodes.has(node.id),
		data: { ...node.data, muted },
		domAttributes: { ...node.domAttributes, ...mark },
	};
}
