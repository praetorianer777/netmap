import { render, waitFor } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import type { Graph, GraphLink, GraphNode, Location } from "../api";
import { TopologyMap } from "./TopologyMap";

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

function link(id: string, a: string, b: string): GraphLink {
	return {
		id,
		type: "cable",
		layer: "physical",
		ridesOver: [],
		attrs: [],
		a,
		b,
	};
}

const locations: Location[] = [
	{ id: "fra1", level: "site" },
	{ id: "ber1", level: "site" },
];

const graph: Graph = {
	nodes: [node("a1", "fra1"), node("a2", "fra1"), node("b1", "ber1")],
	links: [link("a1-a2", "a1", "a2"), link("a2-b1", "a2", "b1")],
};

afterEach(() => {
	vi.unstubAllGlobals();
});

function position(el: Element): { x: number; y: number } {
	const m = (el as HTMLElement).style.transform.match(
		/translate\((-?[0-9.e+-]+)px,\s*(-?[0-9.e+-]+)px\)/,
	);
	return { x: Number(m?.[1]), y: Number(m?.[2]) };
}

test("a site collapsed before the layout finishes shows as one node with its links", async () => {
	vi.stubGlobal(
		"fetch",
		vi.fn(
			async (url: string) =>
				new Response(
					JSON.stringify(url.endsWith("/positions") ? { positions: {} } : graph),
					{ headers: { "Content-Type": "application/json" } },
				),
		),
	);

	const { container } = render(
		<div style={{ width: 1000, height: 600 }}>
			<TopologyMap locations={locations} collapsedSites={new Set(["fra1"])} />
		</div>,
	);

	const shown = () =>
		[...container.querySelectorAll(".react-flow__node")]
			.map((n) => n.getAttribute("data-id")!)
			.sort();
	await waitFor(() => expect(shown()).toEqual(["b1", "site:fra1"]));
	const site = container.querySelector('.react-flow__node[data-id="site:fra1"]')!;
	expect(site).toHaveTextContent("fra1");
	await waitFor(() =>
		expect(
			[...container.querySelectorAll(".react-flow__edge")].map((e) =>
				e.getAttribute("aria-label"),
			),
		).toEqual([expect.stringMatching(/from site:fra1 to b1/)]),
	);
	expect(position(site)).not.toEqual(position(container.querySelector('.react-flow__node[data-id="b1"]')!));
});
