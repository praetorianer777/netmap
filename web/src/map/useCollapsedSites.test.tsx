import { render } from "@testing-library/react";
import { useEffect, useState } from "react";
import { expect, test } from "vitest";
import type { Graph, GraphNode, Location } from "../api";
import { collapse } from "./collapse";
import type { ElementNode } from "./layout";
import { useCollapsedSites } from "./useCollapsedSites";

function node(id: string, location: string): GraphNode {
	return {
		id,
		type: "switch",
		layer: "physical",
		ridesOver: [],
		location,
		attrs: [],
	};
}

function element(id: string, x: number): ElementNode {
	return {
		id,
		type: "element",
		position: { x, y: 0 },
		data: { label: id, type: "switch", layer: "physical" },
	};
}

const locations: Location[] = [{ id: "fra1", level: "site" }];
const graph: Graph = {
	nodes: [node("a1", "fra1"), node("b1", "ber1")],
	links: [],
};
const view = collapse(graph, locations, new Set(["fra1"]));

test("a site's node is added again when a replacement lands in the same update as the site", () => {
	const seen: string[][] = [];
	function Sites() {
		const [nodes, setNodes] = useState<ElementNode[]>([]);
		useCollapsedSites(view, nodes, [], setNodes);
		// Runs after the hook's effect in the same flush, so the hook's update
		// and this replacement are applied in one render, the way a layout
		// that finishes right after the graph arrives replaces the nodes.
		useEffect(() => {
			setNodes([element("a1", 0), element("b1", 100)]);
		}, []);
		seen.push(nodes.map((n) => n.id).sort());
		return null;
	}
	render(<Sites />);
	expect(seen.at(-1)).toEqual(["a1", "b1", "site:fra1"]);
});
