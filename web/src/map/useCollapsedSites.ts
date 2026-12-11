import { useCallback, useEffect, useMemo } from "react";
import type { Edge } from "@xyflow/react";
import { SITE_TYPE, type CollapsedGraph } from "./collapse";
import { NODE_HEIGHT, NODE_WIDTH, type ElementNode } from "./layout";

type SetNodes = (update: (prev: ElementNode[]) => ElementNode[]) => void;

/**
 * Keeps one React Flow node per collapsed site of view among the nodes
 * setNodes updates, placed where the site's members stand on average, and
 * points edges at the ends view gives their links. Members stay among the
 * nodes, so they return to their place when the site expands. nodes are the
 * nodes setNodes updates: when they lose a site's node, such as when a
 * finished layout replaces them all, the site's node is added again.
 * Double-clicking a site's node calls onExpand with the site's ID.
 */
export function useCollapsedSites(
	view: CollapsedGraph,
	nodes: readonly ElementNode[],
	edges: Edge[],
	setNodes: SetNodes,
	onExpand?: (siteId: string) => void,
) {
	const stale = useMemo(() => {
		const have = new Set(nodes.map((n) => n.id));
		return (
			[...view.sites.keys()].some((id) => !have.has(id)) ||
			nodes.some((n) => n.data.site !== undefined && !view.sites.has(n.id))
		);
	}, [nodes, view]);

	// Runs again for every nodes that are still stale, not only when stale
	// flips: this effect's update and a replacement of all nodes (a finished
	// layout) can land in one render, which drops the site's node again while
	// stale stays true.
	useEffect(() => {
		if (!stale) return;
		setNodes((prev) => {
			const kept = prev.filter(
				(n) => n.data.site === undefined || view.sites.has(n.id),
			);
			const have = new Set(kept.map((n) => n.id));
			const pos = new Map(prev.map((n) => [n.id, n.position]));
			const added: ElementNode[] = [];
			for (const [id, site] of view.sites) {
				if (have.has(id)) continue;
				const at = (view.members.get(id) ?? []).flatMap((m) => {
					const p = pos.get(m);
					return p ? [p] : [];
				});
				const mean = (f: (p: { x: number; y: number }) => number) =>
					at.length === 0 ? 0 : at.reduce((s, p) => s + f(p), 0) / at.length;
				const count = view.members.get(id)?.length ?? 0;
				added.push({
					id,
					type: "element",
					position: { x: mean((p) => p.x), y: mean((p) => p.y) },
					width: NODE_WIDTH,
					height: NODE_HEIGHT,
					data: {
						label: view.labels.get(id) ?? site,
						type: SITE_TYPE,
						layer: "physical",
						site,
						detail: `site · ${count} ${count === 1 ? "node" : "nodes"}`,
					},
				});
			}
			return added.length === 0 && kept.length === prev.length
				? prev
				: [...kept, ...added];
		});
	}, [view, nodes, setNodes, stale]);

	const shownEdges = useMemo(() => {
		const links = new Map(view.links.map((l) => [l.id, l]));
		return edges.map((e) => {
			const l = links.get(e.id);
			return l && (l.a !== e.source || l.b !== e.target)
				? { ...e, source: l.a, target: l.b }
				: e;
		});
	}, [view, edges]);

	const onNodeDoubleClick = useCallback(
		(_: unknown, n: ElementNode) => {
			if (n.data.site !== undefined) onExpand?.(n.data.site);
		},
		[onExpand],
	);

	return { edges: shownEdges, onNodeDoubleClick };
}
