import { expect, test } from "vitest";
import type { Graph, GraphNode, Layer } from "../api";
import { visibleElements } from "./filter";

function el(id: string, layer: Layer): GraphNode {
	return { id, type: "t", layer, attrs: [], ridesOver: [] };
}

const graph: Graph = {
	nodes: [
		el("p1", "physical"),
		el("p2", "physical"),
		el("e1", "l2"),
		el("r1", "l3"),
	],
	links: [
		{ ...el("cable", "physical"), a: "p1", b: "p2" },
		{ ...el("access", "l2"), a: "p1", b: "e1" },
		{ ...el("route", "l3"), a: "r1", b: "r1" },
		{ ...el("cross", "l2"), a: "p2", b: "r1" },
	],
};

const ids = (s: Set<string>) => [...s].sort();

test("all layers show every node and link", () => {
	const v = visibleElements(graph, new Set<Layer>(["physical", "l2", "l3"]));
	expect(ids(v.nodes)).toEqual(["e1", "p1", "p2", "r1"]);
	expect(ids(v.links)).toEqual(["access", "cable", "cross", "route"]);
});

test("one layer shows its nodes and the links among them", () => {
	const v = visibleElements(graph, new Set<Layer>(["physical"]));
	expect(ids(v.nodes)).toEqual(["p1", "p2"]);
	expect(ids(v.links)).toEqual(["cable"]);
});

test("a link is hidden when its own layer is off, even with both ends shown", () => {
	const v = visibleElements(graph, new Set<Layer>(["physical", "l3"]));
	expect(ids(v.nodes)).toEqual(["p1", "p2", "r1"]);
	expect(ids(v.links)).toEqual(["cable", "route"]);
});

test("a link on a selected layer shows and mutes its ends on layers that are off", () => {
	const v = visibleElements(graph, new Set<Layer>(["l2", "l3"]));
	expect(ids(v.nodes)).toEqual(["e1", "r1"]);
	expect(ids(v.links)).toEqual(["access", "cross", "route"]);
	expect(ids(v.muted)).toEqual(["p1", "p2"]);
});

test("nodes on selected layers are never muted", () => {
	for (const layers of [
		["physical", "l2", "l3"],
		["physical"],
		["physical", "l3"],
	] as Layer[][]) {
		expect(visibleElements(graph, new Set(layers)).muted.size).toBe(0);
	}
});

test("a node on a layer that is off and without a shown link stays hidden", () => {
	const v = visibleElements(graph, new Set<Layer>(["l3"]));
	expect(ids(v.nodes)).toEqual(["r1"]);
	expect(ids(v.links)).toEqual(["route"]);
	expect(v.muted.size).toBe(0);
});

test("a link to a node missing from the graph is not shown", () => {
	const v = visibleElements(
		{ nodes: graph.nodes, links: [{ ...el("ghost", "l2"), a: "e1", b: "nope" }] },
		new Set<Layer>(["l2"]),
	);
	expect(v.links.size).toBe(0);
	expect(v.muted.size).toBe(0);
});

test("no layer shows nothing", () => {
	const v = visibleElements(graph, new Set<Layer>());
	expect(v.nodes.size).toBe(0);
	expect(v.links.size).toBe(0);
	expect(v.muted.size).toBe(0);
});
