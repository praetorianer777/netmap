import { expect, test } from "vitest";
import { generateGraph } from "../../e2e/graph";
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
