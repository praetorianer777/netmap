import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import type { Graph, GraphLink, GraphNode, Location } from "../api";
import { verifies } from "../test/req";
import { LayeredMap } from "./LayeredMap";

const at = "2026-12-01T00:00:00Z";

function node(id: string, location: string): GraphNode {
	return {
		id,
		type: "switch",
		layer: "physical",
		ridesOver: [],
		location,
		attrs: [
			{ name: "hostname", state: "observed", value: id, source: "test", at },
		],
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
	{ id: "eu", level: "region" },
	{ id: "fra1", level: "site", parent: "eu" },
	{ id: "fra1-b1", level: "building", parent: "fra1" },
	{ id: "fra1-rack", level: "rack", parent: "fra1-room" },
	{ id: "fra1-room", level: "room", parent: "fra1-b1" },
	{ id: "ber1", level: "site", parent: "eu" },
];

const graph: Graph = {
	nodes: [
		node("a1", "fra1"),
		node("a2", "fra1-b1"),
		node("a3", "fra1-rack"),
		node("b1", "ber1"),
		node("b2", "ber1"),
	],
	links: [
		link("a1-a2", "a1", "a2"),
		link("a2-a3", "a2", "a3"),
		link("a1-b1", "a1", "b1"),
		link("a3-b2", "a3", "b2"),
		link("b1-b2", "b1", "b2"),
	],
};

afterEach(() => {
	vi.unstubAllGlobals();
});

function shownNodes(container: HTMLElement): string[] {
	return [...container.querySelectorAll(".react-flow__node")]
		.map((n) => n.getAttribute("data-id")!)
		.sort();
}

function shownEdges(container: HTMLElement): string[] {
	return [...container.querySelectorAll(".react-flow__edge")]
		.map((e) => e.getAttribute("data-id")!)
		.sort();
}

function edgeEnds(container: HTMLElement, id: string): [string, string] {
	const el = container.querySelector(`.react-flow__edge[data-id="${id}"]`)!;
	const label = el.getAttribute("aria-label") ?? "";
	return label.match(/from (\S+) to (\S+)/)!.slice(1, 3) as [string, string];
}

test("collapsing a site shows it as one node", async (ctx) => {
	verifies(ctx, "NETMAP-R34");
	vi.stubGlobal(
		"fetch",
		vi.fn(
			async (url: string) =>
				new Response(
					JSON.stringify(
						url.endsWith("/locations")
							? { locations }
							: url.startsWith("/api/v1/nodes/")
								? graph.nodes.find((n) => url.endsWith(`/${n.id}`))
								: graph,
					),
					{ headers: { "Content-Type": "application/json" } },
				),
		),
	);

	const { container } = render(
		<div style={{ width: 1000, height: 600 }}>
			<LayeredMap />
		</div>,
	);

	const fra1 = await screen.findByRole("checkbox", {
		name: "Collapse site fra1",
	});
	expect(fra1).not.toBeChecked();
	expect(
		screen.getByRole("checkbox", { name: "Collapse site ber1" }),
	).not.toBeChecked();
	await waitFor(() => expect(shownEdges(container)).toHaveLength(5));
	expect(shownNodes(container)).toEqual(["a1", "a2", "a3", "b1", "b2"]);

	fireEvent.click(container.querySelector('.react-flow__node[data-id="a1"]')!);
	await waitFor(() =>
		expect(container.querySelector('[data-faded="true"]')).not.toBeNull(),
	);

	fireEvent.click(fra1);
	await waitFor(() =>
		expect(shownNodes(container)).toEqual(["b1", "b2", "site:fra1"]),
	);
	const site = container.querySelector(
		'.react-flow__node[data-id="site:fra1"]',
	)!;
	expect(site).toHaveTextContent("fra1");
	for (const name of ["a1", "a2", "a3"]) {
		expect(screen.queryByText(name)).not.toBeInTheDocument();
	}
	await waitFor(() =>
		expect(shownEdges(container)).toEqual(["a1-b1", "a3-b2", "b1-b2"]),
	);
	expect(edgeEnds(container, "a1-b1")).toEqual(["site:fra1", "b1"]);
	expect(edgeEnds(container, "a3-b2")).toEqual(["site:fra1", "b2"]);
	expect(edgeEnds(container, "b1-b2")).toEqual(["b1", "b2"]);
	expect(container.querySelector('[data-faded="true"]')).toBeNull();

	fireEvent.click(fra1);
	await waitFor(() =>
		expect(shownNodes(container)).toEqual(["a1", "a2", "a3", "b1", "b2"]),
	);
	await waitFor(() => expect(shownEdges(container)).toHaveLength(5));
	expect(edgeEnds(container, "a1-b1")).toEqual(["a1", "b1"]);

	fireEvent.click(fra1);
	await waitFor(() =>
		expect(shownNodes(container)).toEqual(["b1", "b2", "site:fra1"]),
	);
	fireEvent.doubleClick(
		container.querySelector('.react-flow__node[data-id="site:fra1"]')!,
	);
	await waitFor(() =>
		expect(shownNodes(container)).toEqual(["a1", "a2", "a3", "b1", "b2"]),
	);
	expect(fra1).not.toBeChecked();
});
