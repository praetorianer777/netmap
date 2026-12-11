import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import type { Graph, GraphNode } from "../api";
import { verifies } from "../test/req";
import { LayeredMap } from "./LayeredMap";

const at = "2026-12-01T00:00:00Z";

function el(
	id: string,
	type: string,
	layer: GraphNode["layer"],
	name: string,
): GraphNode {
	return {
		id,
		type,
		layer,
		ridesOver: [],
		attrs: [
			{ name: "name", state: "observed", value: name, source: "test", at },
		],
	};
}

const graph: Graph = {
	nodes: [
		el("n1", "device", "physical", "core-1"),
		el("n2", "device", "physical", "edge-1"),
		el("n3", "vlan", "l2", "vlan-10"),
		el("n4", "prefix", "l3", "10.0.0.0/24"),
	],
	links: [
		{ ...el("l1", "cable", "physical", "core-edge"), a: "n1", b: "n2" },
		{ ...el("l2", "member", "l2", "core-vlan"), a: "n1", b: "n3" },
		{ ...el("l3", "carries", "l3", "vlan-prefix"), a: "n3", b: "n4" },
	],
};

afterEach(() => {
	vi.unstubAllGlobals();
});

function shownNodes(container: HTMLElement): string[] {
	return [
		...container.querySelectorAll(
			'.react-flow__node:not([data-muted="true"])',
		),
	]
		.map((n) => n.getAttribute("data-id")!)
		.sort();
}

function mutedNodes(container: HTMLElement): string[] {
	return [...container.querySelectorAll('.react-flow__node[data-muted="true"]')]
		.map((n) => n.getAttribute("data-id")!)
		.sort();
}

function shownEdges(container: HTMLElement): string[] {
	return [...container.querySelectorAll(".react-flow__edge")]
		.map((e) => e.getAttribute("data-id")!)
		.sort();
}

test("map shows only the selected layers", async (ctx) => {
	verifies(ctx, "NETMAP-R32");
	vi.stubGlobal(
		"fetch",
		vi.fn(
			async (url: string) =>
				new Response(
					JSON.stringify(url.endsWith("/locations") ? { locations: [] } : graph),
					{ headers: { "Content-Type": "application/json" } },
				),
		),
	);

	const { container } = render(
		<div style={{ width: 1000, height: 600 }}>
			<LayeredMap />
		</div>,
	);

	for (const layer of ["optical", "physical", "l2", "l3", "overlay", "cloud"]) {
		expect(screen.getByRole("checkbox", { name: layer })).toBeChecked();
	}
	expect(await screen.findByText("core-1")).toBeInTheDocument();
	await waitFor(() =>
		expect(shownEdges(container)).toEqual(["l1", "l2", "l3"]),
	);
	expect(shownNodes(container)).toEqual(["n1", "n2", "n3", "n4"]);

	fireEvent.click(screen.getByRole("checkbox", { name: "l2" }));
	fireEvent.click(screen.getByRole("checkbox", { name: "l3" }));
	await waitFor(() => expect(shownNodes(container)).toEqual(["n1", "n2"]));
	expect(shownEdges(container)).toEqual(["l1"]);
	expect(screen.getByText("core-1")).toBeInTheDocument();
	expect(screen.queryByText("vlan-10")).not.toBeInTheDocument();
	expect(screen.queryByText("10.0.0.0/24")).not.toBeInTheDocument();

	fireEvent.click(screen.getByRole("checkbox", { name: "physical" }));
	fireEvent.click(screen.getByRole("checkbox", { name: "l2" }));
	fireEvent.click(screen.getByRole("checkbox", { name: "l3" }));
	await waitFor(() => expect(shownNodes(container)).toEqual(["n3", "n4"]));
	expect(shownEdges(container)).toEqual(["l2", "l3"]);
	expect(mutedNodes(container)).toEqual(["n1"]);
	expect(screen.queryByText("edge-1")).not.toBeInTheDocument();
	expect(screen.getByText("vlan-10")).toBeInTheDocument();

	fireEvent.click(screen.getByRole("checkbox", { name: "physical" }));
	await waitFor(() =>
		expect(shownEdges(container)).toEqual(["l1", "l2", "l3"]),
	);
	expect(shownNodes(container)).toEqual(["n1", "n2", "n3", "n4"]);
	expect(mutedNodes(container)).toEqual([]);
});

test("hidden-layer endpoints are shown muted", async (ctx) => {
	verifies(ctx, "NETMAP-R40");
	vi.stubGlobal(
		"fetch",
		vi.fn(
			async (url: string) =>
				new Response(
					JSON.stringify(
						url.endsWith("/locations") ? { locations: [] } : graph,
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
	await waitFor(() =>
		expect(shownEdges(container)).toEqual(["l1", "l2", "l3"]),
	);
	expect(mutedNodes(container)).toEqual([]);

	fireEvent.click(screen.getByRole("checkbox", { name: "physical" }));
	fireEvent.click(screen.getByRole("checkbox", { name: "l2" }));
	await waitFor(() => expect(shownEdges(container)).toEqual(["l3"]));
	expect(shownNodes(container)).toEqual(["n4"]);
	expect(mutedNodes(container)).toEqual(["n3"]);
	expect(
		container.querySelector('[data-id="n3"] .border-dashed'),
	).toBeInTheDocument();
	expect(screen.getByText("vlan-10")).toBeInTheDocument();
	expect(screen.queryByText("core-1")).not.toBeInTheDocument();
	expect(screen.queryByText("edge-1")).not.toBeInTheDocument();

	fireEvent.click(screen.getByRole("checkbox", { name: "l2" }));
	await waitFor(() =>
		expect(container.querySelector('[data-id="n3"]')).toHaveAttribute(
			"data-muted",
			"false",
		),
	);
	expect(shownNodes(container)).toEqual(["n3", "n4"]);
	expect(shownEdges(container)).toEqual(["l2", "l3"]);
	expect(mutedNodes(container)).toEqual(["n1"]);

	fireEvent.click(screen.getByRole("checkbox", { name: "physical" }));
	await waitFor(() => expect(mutedNodes(container)).toEqual([]));
	expect(shownNodes(container)).toEqual(["n1", "n2", "n3", "n4"]);
});

test("shows a no-layer-selected message when every layer is switched off", async (ctx) => {
	verifies(ctx, "NETMAP-R101");
	vi.stubGlobal(
		"fetch",
		vi.fn(
			async (url: string) =>
				new Response(
					JSON.stringify(
						url.endsWith("/locations") ? { locations: [] } : graph,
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
	await waitFor(() =>
		expect(shownEdges(container)).toEqual(["l1", "l2", "l3"]),
	);
	const map = container.querySelector(".react-flow")!;
	const message = /no layer is selected/i;
	expect(screen.queryByText(message)).not.toBeInTheDocument();
	expect(map).toBeVisible();

	const layers = ["optical", "physical", "l2", "l3", "overlay", "cloud"];
	for (const layer of layers.slice(0, -1)) {
		fireEvent.click(screen.getByRole("checkbox", { name: layer }));
	}
	expect(screen.queryByText(message)).not.toBeInTheDocument();
	fireEvent.click(screen.getByRole("checkbox", { name: "cloud" }));

	expect(screen.getByRole("status")).toHaveTextContent(message);
	expect(map).not.toBeVisible();

	fireEvent.click(screen.getByRole("checkbox", { name: "physical" }));
	expect(screen.queryByText(message)).not.toBeInTheDocument();
	expect(map).toBeVisible();
	await waitFor(() => expect(shownNodes(container)).toEqual(["n1", "n2"]));
});
