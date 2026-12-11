import { expect, test } from "vitest";
import { generateGraph } from "../../e2e/graph";
import type { AttrValue, GraphNode } from "../api";
import { verifies } from "../test/req";
import { ELK_MAX_NODES, layout } from "./layout";

test("a graph above the ELK limit is laid out in one band per layer, cloud on top", async () => {
	const graph = generateGraph(ELK_MAX_NODES * 2, ELK_MAX_NODES * 4);
	const { nodes, edges } = await layout(graph);

	expect(nodes).toHaveLength(graph.nodes.length);
	expect(edges).toHaveLength(graph.links.length);
	const spots = new Set(nodes.map((n) => `${n.position.x},${n.position.y}`));
	expect(spots.size).toBe(nodes.length);

	const order = ["cloud", "overlay", "l3", "l2", "physical", "optical"];
	const rows = order.map((layer) => {
		const ys = nodes
			.filter((n) => n.data.layer === layer)
			.map((n) => n.position.y);
		return { top: Math.min(...ys), bottom: Math.max(...ys) };
	});
	for (let i = 1; i < rows.length; i++) {
		expect(rows[i]!.top).toBeGreaterThan(rows[i - 1]!.bottom);
	}
});

test("labels a node with its observed name before its intended name and falls back to its ID", async (ctx) => {
	verifies(ctx, "NETMAP-R96");
	const value = (
		name: string,
		state: AttrValue["state"],
		v: string,
	): AttrValue => ({ name, state, value: v, source: "test", at: "2026-12-01T00:00:00Z" });
	const node = (id: string, attrs: AttrValue[]): GraphNode => ({
		id,
		type: "device",
		layer: "physical",
		ridesOver: [],
		attrs,
	});
	const graph = {
		nodes: [
			node("by-name", [
				value("name", "intended", "core-planned"),
				value("name", "observed", "core-running"),
				value("hostname", "observed", "core.example.net"),
			]),
			node("by-hostname", [
				value("hostname", "intended", "edge-planned"),
				value("hostname", "observed", "edge-running"),
			]),
			node("intended-only", [value("name", "intended", "spare-planned")]),
			node("unnamed", [value("serial", "observed", "SN123")]),
		],
		links: [],
	};

	const { nodes } = await layout(graph);
	const labels = Object.fromEntries(nodes.map((n) => [n.id, n.data.label]));

	expect(labels).toEqual({
		"by-name": "core-running",
		"by-hostname": "edge-running",
		"intended-only": "spare-planned",
		unnamed: "unnamed",
	});
});
