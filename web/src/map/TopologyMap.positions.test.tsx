import {
	act,
	fireEvent,
	render,
	screen,
	waitFor,
} from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import type { Graph, GraphNode, Location } from "../api";
import { verifies } from "../test/req";
import type { Positions } from "./positions";
import { TopologyMap } from "./TopologyMap";

function node(id: string): GraphNode {
	return { id, type: "device", layer: "physical", ridesOver: [], attrs: [] };
}

/** Answers the map's requests like the API would, from memory. */
function fakeServer(graph: Graph) {
	const state = { graph, positions: {} as Positions, puts: [] as Positions[] };
	const json = (body: unknown) =>
		new Response(JSON.stringify(body), {
			headers: { "Content-Type": "application/json" },
		});
	const fetchMock = vi.fn(
		async (input: RequestInfo | URL, init?: RequestInit) => {
			const url = String(input);
			const method = init?.method ?? "GET";
			if (method === "GET" && url === "/api/v1/graph") {
				return json(state.graph);
			}
			if (method === "GET" && url === "/api/v1/positions") {
				return json({ positions: state.positions });
			}
			if (method === "PUT" && url === "/api/v1/positions") {
				const { positions } = JSON.parse(String(init?.body)) as {
					positions: Positions;
				};
				state.puts.push(positions);
				state.positions = { ...state.positions, ...positions };
				return new Response(null, { status: 204 });
			}
			return new Response(JSON.stringify({ error: "no such route" }), {
				status: 404,
			});
		},
	);
	vi.stubGlobal("fetch", fetchMock);
	return state;
}

afterEach(() => {
	vi.unstubAllGlobals();
});

// See TopologyMap.test.tsx: d3-drag reads event.view, which jsdom refuses
// as a MouseEvent option, so it is attached after the event is built.
function drag(el: Element, dx: number, dy: number) {
	const view = el.ownerDocument.defaultView!;
	const send = (
		type: string,
		target: Element | Window,
		x: number,
		y: number,
	) => {
		const ev = new MouseEvent(type, {
			bubbles: true,
			cancelable: true,
			button: 0,
			buttons: 1,
			clientX: x,
			clientY: y,
		});
		Object.defineProperty(ev, "view", { value: view });
		fireEvent(target, ev);
	};
	send("mousedown", el, 100, 100);
	send("mousemove", view, 100 + dx / 2, 100 + dy / 2);
	send("mousemove", view, 100 + dx, 100 + dy);
	send("mouseup", view, 100 + dx, 100 + dy);
}

// React Flow binds d3-drag to a node in a passive effect, which can run after
// the node is already in the DOM, and a mousedown before then is lost. d3
// keeps a selection's listeners in __on, so the drag waits for its own.
async function draggable(el: Element) {
	await waitFor(() =>
		expect(
			(el as Element & { __on?: { type: string; name: string }[] }).__on,
		).toContainEqual(
			expect.objectContaining({ type: "mousedown", name: "drag" }),
		),
	);
}

function position(el: HTMLElement): { x: number; y: number } {
	const m = el.style.transform.match(
		/translate\((-?[0-9.e+-]+)px,\s*(-?[0-9.e+-]+)px\)/,
	);
	return { x: Number(m?.[1]), y: Number(m?.[2]) };
}

async function renderMap() {
	const view = render(
		<div style={{ width: 800, height: 600 }}>
			<TopologyMap />
		</div>,
	);
	await screen.findByText("a");
	const el = (id: string) =>
		view.container.querySelector<HTMLElement>(
			`.react-flow__node[data-id="${id}"]`,
		)!;
	return { ...view, el };
}

test("node positions survive reload and import", async (ctx) => {
	verifies(ctx, "NETMAP-R35");
	const server = fakeServer({
		nodes: [node("a"), node("b")],
		links: [{ ...node("ab"), type: "cable", a: "a", b: "b" }],
	});

	const first = await renderMap();
	const laidOut = position(first.el("a"));
	await draggable(first.el("a"));
	await act(async () => drag(first.el("a"), 120, 80));
	await waitFor(() => expect(server.puts).toHaveLength(1));
	const moved = position(first.el("a"));
	expect(moved.x).toBeGreaterThan(laidOut.x);
	expect(moved.y).toBeGreaterThan(laidOut.y);
	expect(server.puts[0]).toEqual({ a: moved });
	const bAt = position(first.el("b"));
	first.unmount();

	const reloaded = await renderMap();
	expect(position(reloaded.el("a"))).toEqual(moved);
	expect(position(reloaded.el("b"))).toEqual(bAt);
	reloaded.unmount();

	server.graph = {
		nodes: [node("c"), ...server.graph.nodes],
		links: [
			...server.graph.links,
			{ ...node("bc"), type: "cable", a: "b", b: "c" },
		],
	};
	const imported = await renderMap();
	await screen.findByText("c");
	expect(position(imported.el("a"))).toEqual(moved);
	const c = position(imported.el("c"));
	expect(Number.isFinite(c.x) && Number.isFinite(c.y)).toBe(true);
	expect(c).not.toEqual(moved);
	expect(server.puts).toHaveLength(1);
});

test("a collapsed site's node is not stored when dragged", async () => {
	const located = (id: string): GraphNode => ({ ...node(id), location: "fra1" });
	const server = fakeServer({
		nodes: [node("a"), located("s1"), located("s2")],
		links: [],
	});
	const locations: Location[] = [{ id: "fra1", level: "site" }];
	const map = (collapsed: ReadonlySet<string>) => (
		<div style={{ width: 800, height: 600 }}>
			<TopologyMap locations={locations} collapsedSites={collapsed} />
		</div>
	);
	const { container, rerender } = render(map(new Set()));
	await screen.findByText("a");
	rerender(map(new Set(["fra1"])));
	const site = await waitFor(() => {
		const el = container.querySelector<HTMLElement>(
			'.react-flow__node[data-id="site:fra1"]',
		);
		expect(el).not.toBeNull();
		return el!;
	});
	const before = position(site);
	await draggable(site);
	await act(async () => drag(site, 60, 40));
	await waitFor(() => expect(position(site)).not.toEqual(before));
	expect(server.puts).toEqual([]);
});
