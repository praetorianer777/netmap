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

test("a link is hidden when one of its ends is on a layer that is off", () => {
	const v = visibleElements(graph, new Set<Layer>(["l2", "l3"]));
	expect(ids(v.nodes)).toEqual(["e1", "r1"]);
	expect(ids(v.links)).toEqual(["route"]);
});

test("no layer shows nothing", () => {
	const v = visibleElements(graph, new Set<Layer>());
	expect(v.nodes.size).toBe(0);
	expect(v.links.size).toBe(0);
});
