import { locationLabel, type Graph, type GraphLink, type GraphNode, type Location } from "../api";
import type { Visible } from "./filter";

/** The type of the node that stands in for a collapsed site. */
export const SITE_TYPE = "site";

/** The ID of the node that stands in for the collapsed site siteId. */
export function siteNodeId(siteId: string): string {
	return `site:${siteId}`;
}

/** A graph in which collapsed sites stand as one node each. */
export interface CollapsedGraph extends Graph {
	/** Maps the node of each collapsed site to the site's ID. */
	sites: Map<string, string>;
	/** Maps the node of each collapsed site to the IDs of the nodes it stands for. */
	members: Map<string, string[]>;
	/** Maps the node of each collapsed site to the site's name, or its ID when it has none. */
	labels: Map<string, string>;
}

/** The sites among locations, in the order given. */
export function sites(locations: readonly Location[]): Location[] {
	return locations.filter((l) => l.level === "site");
}

/**
 * Maps every location at or below a site to that site's ID. Locations above
 * sites, and locations whose chain of parents breaks off, are left out.
 */
export function siteOfLocations(
	locations: readonly Location[],
): Map<string, string> {
	const byId = new Map(locations.map((l) => [l.id, l]));
	const out = new Map<string, string>();
	for (const start of locations) {
		const seen = new Set<string>();
		let cur: Location | undefined = start;
		while (cur && cur.level !== "site" && !seen.has(cur.id)) {
			seen.add(cur.id);
			cur = cur.parent === undefined ? undefined : byId.get(cur.parent);
		}
		if (cur?.level === "site") out.set(start.id, cur.id);
	}
	return out;
}

/**
 * Replaces the nodes of each collapsed site, including those placed in its
 * buildings, rooms and racks, by one node of type SITE_TYPE. Links between
 * two nodes of the same collapsed site disappear; links that leave it are
 * kept under their own IDs, one per link, and end at the site's node
 * instead. Rides-over references to replaced nodes and dropped links point
 * at the site's node. A collapsed site without nodes in the graph yields no
 * node.
 */
export function collapse(
	graph: Graph,
	locations: readonly Location[],
	collapsed: ReadonlySet<string>,
): CollapsedGraph {
	const siteOf = siteOfLocations(locations);
	const byLocation = new Map(locations.map((l) => [l.id, l]));
	const replace = new Map<string, string>();
	const members = new Map<string, string[]>();
	const siteIds = new Map<string, string>();
	const labels = new Map<string, string>();
	for (const n of graph.nodes) {
		const site = n.location === undefined ? undefined : siteOf.get(n.location);
		if (site === undefined || !collapsed.has(site)) continue;
		const id = siteNodeId(site);
		replace.set(n.id, id);
		siteIds.set(id, site);
		labels.set(id, locationLabel(byLocation.get(site)!));
		members.set(id, [...(members.get(id) ?? []), n.id]);
	}
	if (replace.size === 0) {
		return { ...graph, sites: siteIds, members, labels };
	}

	const inner = new Map<string, GraphLink[]>();
	const links: GraphLink[] = [];
	for (const l of graph.links) {
		const a = replace.get(l.a) ?? l.a;
		const b = replace.get(l.b) ?? l.b;
		if (replace.has(l.a) && replace.has(l.b) && a === b) {
			replace.set(l.id, a);
			inner.set(a, [...(inner.get(a) ?? []), l]);
		} else {
			links.push(a === l.a && b === l.b ? l : { ...l, a, b });
		}
	}

	const remap = (self: string, ids: readonly string[]) => {
		const out = new Set<string>();
		for (const id of ids) {
			const to = replace.get(id) ?? id;
			if (to !== self) out.add(to);
		}
		return [...out];
	};
	const byId = new Map(graph.nodes.map((n) => [n.id, n]));

	const nodes: GraphNode[] = [];
	const emitted = new Set<string>();
	for (const n of graph.nodes) {
		const id = replace.get(n.id);
		if (id === undefined) {
			nodes.push(remapped(n, remap(n.id, n.ridesOver)));
			continue;
		}
		if (emitted.has(id)) continue;
		emitted.add(id);
		const parts = [
			...(members.get(id) ?? []).map((m) => byId.get(m)!),
			...(inner.get(id) ?? []),
		];
		nodes.push({
			id,
			type: SITE_TYPE,
			layer: "physical",
			attrs: [],
			ridesOver: remap(
				id,
				parts.flatMap((p) => p.ridesOver),
			),
		});
	}

	return {
		nodes,
		links: links.map((l) => remapped(l, remap(l.id, l.ridesOver))),
		sites: siteIds,
		members,
		labels,
	};
}

function remapped<T extends GraphNode>(el: T, ridesOver: string[]): T {
	const same =
		ridesOver.length === el.ridesOver.length &&
		ridesOver.every((id, i) => id === el.ridesOver[i]);
	return same ? el : { ...el, ridesOver };
}

/**
 * Carries the visibility of the uncollapsed graph over to its collapsed
 * form: a site's node is visible when any of its nodes is, every other node
 * and every link when it was visible before. Ends of visible links that are
 * not visible themselves are muted, as visibleElements mutes them.
 */
export function collapsedVisible(
	visible: Visible,
	graph: CollapsedGraph,
): Visible {
	const nodes = new Set<string>();
	for (const n of graph.nodes) {
		const members = graph.members.get(n.id);
		if (
			members
				? members.some((m) => visible.nodes.has(m))
				: visible.nodes.has(n.id)
		) {
			nodes.add(n.id);
		}
	}
	const links = new Set<string>();
	const muted = new Set<string>();
	for (const l of graph.links) {
		if (!visible.links.has(l.id)) continue;
		links.add(l.id);
		for (const end of [l.a, l.b]) {
			if (!nodes.has(end)) muted.add(end);
		}
	}
	return { nodes, links, muted };
}
