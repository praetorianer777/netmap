import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import type { Graph, GraphNode } from "../api";
import { interactive } from "../test/flow";
import { verifies } from "../test/req";
import { layout } from "./layout";
import type { Positions } from "./positions";
import { TopologyMap } from "./TopologyMap";

function node(id: string): GraphNode {
	return { id, type: "device", layer: "physical", ridesOver: [], attrs: [] };
}

const graph: Graph = {
	nodes: [node("a"), node("b"), node("c")],
	links: [
		{ ...node("ab"), type: "cable", a: "a", b: "b" },
		{ ...node("bc"), type: "cable", a: "b", b: "c" },
	],
};

/** Answers the map's requests like the API would, from memory. */
function fakeServer(positions: Positions) {
	const state = { positions, deletes: [] as string[] };
	const json = (body: unknown) =>
		new Response(JSON.stringify(body), {
			headers: { "Content-Type": "application/json" },
		});
	vi.stubGlobal(
		"fetch",
		vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
			const url = new URL(String(input), "http://netmap.test");
			const method = init?.method ?? "GET";
			if (method === "GET" && url.pathname === "/api/v1/graph") {
				return json(graph);
			}
			if (method === "GET" && url.pathname === "/api/v1/positions") {
				return json({ positions: state.positions });
			}
			if (method === "DELETE" && url.pathname === "/api/v1/positions") {
				state.deletes.push(url.search);
				if (url.searchParams.get("all") === "true") {
					state.positions = {};
				} else {
					const next = { ...state.positions };
					for (const id of url.searchParams.getAll("node")) delete next[id];
					state.positions = next;
				}
				return new Response(null, { status: 204 });
			}
			return new Response(JSON.stringify({ error: "no such route" }), {
				status: 404,
			});
		}),
	);
	return state;
}

afterEach(() => {
	vi.unstubAllGlobals();
});

function position(el: HTMLElement): { x: number; y: number } {
	const m = el.style.transform.match(
		/translate\((-?[0-9.e+-]+)px,\s*(-?[0-9.e+-]+)px\)/,
	);
	return { x: Number(m?.[1]), y: Number(m?.[2]) };
}

test("resetting the layout deletes saved positions and places the nodes automatically again", async (ctx) => {
	verifies(ctx, "NETMAP-R103");
	const stored: Positions = {
		a: { x: 900, y: 900 },
		b: { x: -700, y: 400 },
		c: { x: 300, y: -500 },
	};
	const server = fakeServer(stored);
	const auto = new Map(
		(await layout(graph)).nodes.map((n) => [n.id, n.position]),
	);

	const { container } = render(
		<div style={{ width: 800, height: 600 }}>
			<TopologyMap />
		</div>,
	);
	await screen.findByText("a");
	const el = (id: string) =>
		container.querySelector<HTMLElement>(`.react-flow__node[data-id="${id}"]`)!;
	for (const id of ["a", "b", "c"]) {
		expect(position(el(id))).toEqual(stored[id]);
	}

	const selected = screen.getByRole("button", { name: "Reset selected" });
	expect(selected).toBeDisabled();
	await interactive(el("a"));
	fireEvent.click(el("a"));
	await waitFor(() => expect(selected).toBeEnabled());
	fireEvent.click(selected);
	await waitFor(() => expect(position(el("a"))).toEqual(auto.get("a")));
	expect(server.deletes).toEqual(["?node=a"]);
	expect(server.positions).toEqual({ b: stored.b, c: stored.c });
	expect(position(el("b"))).toEqual(stored.b);
	expect(position(el("c"))).toEqual(stored.c);

	fireEvent.click(screen.getByRole("button", { name: "Reset layout" }));
	await waitFor(() => expect(position(el("b"))).toEqual(auto.get("b")));
	expect(position(el("c"))).toEqual(auto.get("c"));
	expect(position(el("a"))).toEqual(auto.get("a"));
	expect(server.deletes).toEqual(["?node=a", "?all=true"]);
	expect(server.positions).toEqual({});
});

test("a failed reset says so and keeps the nodes where they are", async () => {
	fakeServer({ a: { x: 900, y: 900 } });
	const fetchOk = globalThis.fetch;
	vi.stubGlobal(
		"fetch",
		vi.fn(async (input: RequestInfo | URL, init?: RequestInit) =>
			init?.method === "DELETE"
				? new Response(JSON.stringify({ error: "disk full" }), {
						status: 500,
						statusText: "Internal Server Error",
					})
				: fetchOk(input, init),
		),
	);

	const { container } = render(
		<div style={{ width: 800, height: 600 }}>
			<TopologyMap />
		</div>,
	);
	await screen.findByText("a");
	fireEvent.click(screen.getByRole("button", { name: "Reset layout" }));
	expect(await screen.findByRole("alert")).toHaveTextContent(
		"The layout could not be reset",
	);
	const a = container.querySelector<HTMLElement>(
		'.react-flow__node[data-id="a"]',
	)!;
	expect(position(a)).toEqual({ x: 900, y: 900 });
});
