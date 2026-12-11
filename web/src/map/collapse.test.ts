import { describe, expect, test } from "vitest";
import type { Graph, GraphLink, GraphNode, Location } from "../api";
import { collapse, collapsedVisible, siteOfLocations } from "./collapse";
import { underlay } from "./ridesOver";

function node(
	id: string,
	location?: string,
	ridesOver: string[] = [],
): GraphNode {
	return {
		id,
		type: "device",
		layer: "physical",
		attrs: [],
		ridesOver,
		location,
	};
}

function link(
	id: string,
	a: string,
	b: string,
	ridesOver: string[] = [],
): GraphLink {
	return { ...node(id, undefined, ridesOver), type: "cable", a, b };
}

const locations: Location[] = [
	{ id: "eu", level: "region" },
	{ id: "fra", level: "site", parent: "eu" },
	{ id: "fra-b1", level: "building", parent: "fra" },
	{ id: "fra-b1-r1", level: "room", parent: "fra-b1" },
	{ id: "fra-rack", level: "rack", parent: "fra-b1-r1" },
	{ id: "ber", level: "site", parent: "eu" },
	{ id: "empty", level: "site", parent: "eu" },
];

const graph: Graph = {
	nodes: [
		node("f1", "fra"),
		node("f2", "fra-rack"),
		node("f3", "fra-b1"),
		node("b1", "ber"),
		node("b2", "ber"),
		node("x", "eu"),
		node("loose"),
		node("vm", undefined, ["f2"]),
	],
	links: [
		link("f1-f2", "f1", "f2"),
		link("f2-f3", "f2", "f3"),
		link("f1-b1", "f1", "b1"),
		link("f2-b1", "f2", "b1"),
		link("b1-b2", "b1", "b2"),
		link("f3-x", "f3", "x"),
		link("loose-loose", "loose", "loose"),
		link("tunnel", "vm", "b2", ["f1-b1", "f1-f2"]),
	],
};

const ids = (els: { id: string }[]) => els.map((e) => e.id).sort();

test("locations below a site belong to it", () => {
	expect(Object.fromEntries(siteOfLocations(locations))).toEqual({
		fra: "fra",
		"fra-b1": "fra",
		"fra-b1-r1": "fra",
		"fra-rack": "fra",
		ber: "ber",
		empty: "empty",
	});
});

test("nothing collapsed leaves the graph as it is", () => {
	const view = collapse(graph, locations, new Set());
	expect(view.nodes).toBe(graph.nodes);
	expect(view.links).toBe(graph.links);
	expect(view.members.size).toBe(0);
});

describe("collapsing one site", () => {
	const view = collapse(graph, locations, new Set(["fra"]));

	test("replaces the site's nodes, also those deeper down, by one node", () => {
		expect(ids(view.nodes)).toEqual([
			"b1",
			"b2",
			"loose",
			"site:fra",
			"vm",
			"x",
		]);
		const site = view.nodes.find((n) => n.id === "site:fra")!;
		expect(site.type).toBe("site");
		expect(view.sites.get("site:fra")).toBe("fra");
		expect(view.members.get("site:fra")).toEqual(["f1", "f2", "f3"]);
	});

	test("drops links inside the site and keeps each link that leaves it", () => {
		expect(ids(view.links)).toEqual([
			"b1-b2",
			"f1-b1",
			"f2-b1",
			"f3-x",
			"loose-loose",
			"tunnel",
		]);
		const ends = Object.fromEntries(view.links.map((l) => [l.id, [l.a, l.b]]));
		expect(ends["f1-b1"]).toEqual(["site:fra", "b1"]);
		expect(ends["f2-b1"]).toEqual(["site:fra", "b1"]);
		expect(ends["f3-x"]).toEqual(["site:fra", "x"]);
		expect(ends["b1-b2"]).toEqual(["b1", "b2"]);
		expect(ends["loose-loose"]).toEqual(["loose", "loose"]);
	});

	test("points rides-over at the site's node", () => {
		expect(view.nodes.find((n) => n.id === "vm")!.ridesOver).toEqual([
			"site:fra",
		]);
		expect(view.links.find((l) => l.id === "tunnel")!.ridesOver).toEqual([
			"f1-b1",
			"site:fra",
		]);
		expect(underlay(view, "tunnel")).toEqual(
			new Set(["tunnel", "f1-b1", "site:fra", "vm", "b2", "b1"]),
		);
	});

	test("shows the site's node while any of its nodes is visible", () => {
		const shown = collapsedVisible(
			{
				nodes: new Set(["f3", "b1", "x"]),
				links: new Set(["f3-x", "f1-f2"]),
				muted: new Set(),
			},
			view,
		);
		expect([...shown.nodes].sort()).toEqual(["b1", "site:fra", "x"]);
		expect([...shown.links]).toEqual(["f3-x"]);
		expect([...shown.muted]).toEqual([]);
	});

	test("mutes the site's node when only links reach it", () => {
		const shown = collapsedVisible(
			{
				nodes: new Set(["b1"]),
				links: new Set(["f1-b1", "f1-f2"]),
				muted: new Set(["f1", "f2"]),
			},
			view,
		);
		expect([...shown.nodes]).toEqual(["b1"]);
		expect([...shown.links]).toEqual(["f1-b1"]);
		expect([...shown.muted]).toEqual(["site:fra"]);
	});
});

test("links between two collapsed sites join their nodes", () => {
	const view = collapse(graph, locations, new Set(["fra", "ber", "empty"]));
	expect(ids(view.nodes)).toEqual(["loose", "site:ber", "site:fra", "vm", "x"]);
	const ends = Object.fromEntries(view.links.map((l) => [l.id, [l.a, l.b]]));
	expect(ends).toEqual({
		"f1-b1": ["site:fra", "site:ber"],
		"f2-b1": ["site:fra", "site:ber"],
		"f3-x": ["site:fra", "x"],
		"loose-loose": ["loose", "loose"],
		tunnel: ["vm", "site:ber"],
	});
});
