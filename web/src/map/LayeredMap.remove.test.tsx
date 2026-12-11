import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import type { Graph, GraphLink, GraphNode } from "../api";
import { interactive } from "../test/flow";
import { verifies } from "../test/req";
import { ElementPanel } from "./ElementPanel";
import { LayeredMap } from "./LayeredMap";

const at = "2026-12-01T00:00:00Z";

function node(id: string): GraphNode {
	return {
		id,
		type: "switch",
		layer: "physical",
		ridesOver: [],
		attrs: [
			{ name: "hostname", state: "observed", value: id, source: "test", at },
			{ name: "note", state: "intended", value: "spare", source: "test", at },
		],
	};
}

const cable: GraphLink = {
	id: "l1",
	type: "cable",
	layer: "physical",
	a: "a1",
	b: "b1",
	ridesOver: [],
	attrs: [],
};

afterEach(() => {
	vi.unstubAllGlobals();
});

function json(body: unknown, status = 200): Response {
	return new Response(JSON.stringify(body), {
		status,
		headers: { "Content-Type": "application/json" },
	});
}

function shownNodes(container: HTMLElement): string[] {
	return [...container.querySelectorAll(".react-flow__node")]
		.map((n) => n.getAttribute("data-id")!)
		.sort();
}

test("a user removes a value and a node, after the refusal names what depends on it", async (ctx) => {
	verifies(ctx, "NETMAP-R106");
	const graph: Graph = { nodes: [node("a1"), node("b1")], links: [cable] };
	const deletes: string[] = [];
	vi.stubGlobal(
		"fetch",
		vi.fn(async (url: string, init?: RequestInit) => {
			const method = init?.method ?? "GET";
			if (method === "DELETE") {
				deletes.push(url);
				if (url === "/api/v1/nodes/a1/attrs/intended/note") {
					const a1 = graph.nodes.find((n) => n.id === "a1")!;
					a1.attrs = a1.attrs.filter((a) => a.name !== "note");
					return json(a1);
				}
				if (url === "/api/v1/nodes/a1") {
					if (graph.links.length > 0) {
						return json(
							{
								error: 'remove node "a1": element in use: links "l1" end at it',
								code: "in_use",
								dependents: { links: ["l1"], ridesOver: [] },
							},
							409,
						);
					}
					graph.nodes = graph.nodes.filter((n) => n.id !== "a1");
					return new Response(null, { status: 204 });
				}
			}
			if (url === "/api/v1/nodes/a1") {
				return json(graph.nodes.find((n) => n.id === "a1"));
			}
			if (url.endsWith("/locations")) return json({ locations: [] });
			if (url.endsWith("/positions")) return json({ positions: {} });
			return json(structuredClone(graph));
		}),
	);

	const { container } = render(
		<div style={{ width: 1000, height: 600 }}>
			<LayeredMap />
		</div>,
	);
	await waitFor(() => expect(shownNodes(container)).toEqual(["a1", "b1"]));
	await interactive(container.querySelector('.react-flow__node[data-id="a1"]')!);
	fireEvent.click(container.querySelector('.react-flow__node[data-id="a1"]')!);
	await screen.findByRole("region", { name: "node a1" });
	fireEvent.keyDown(document.body, { key: "Escape" });
	await waitFor(() =>
		expect(screen.queryByRole("region", { name: "node a1" })).toBeNull(),
	);
	fireEvent.click(container.querySelector('.react-flow__node[data-id="a1"]')!);
	const panel = await screen.findByRole("region", { name: "node a1" });

	fireEvent.click(
		await within(panel).findByRole("button", { name: "Remove intended note" }),
	);
	const dialog = within(panel).getByRole("alertdialog", {
		name: "Confirm removal",
	});
	expect(dialog).toHaveTextContent("Remove the intended value of note?");
	expect(deletes).toEqual([]);
	fireEvent.click(within(dialog).getByRole("button", { name: "Remove" }));
	await waitFor(() =>
		expect(
			within(panel).queryByRole("button", { name: "Remove intended note" }),
		).toBeNull(),
	);
	expect(
		within(panel).getByRole("button", { name: "Remove observed hostname" }),
	).toBeVisible();

	fireEvent.click(within(panel).getByRole("button", { name: "Remove node" }));
	fireEvent.click(
		within(panel).getByRole("button", { name: "Cancel" }),
	);
	expect(within(panel).queryByRole("alertdialog")).toBeNull();
	expect(deletes).toEqual(["/api/v1/nodes/a1/attrs/intended/note"]);

	fireEvent.click(within(panel).getByRole("button", { name: "Remove node" }));
	fireEvent.click(within(panel).getByRole("button", { name: "Remove" }));
	const alert = await within(panel).findByRole("alert");
	expect(alert).toHaveTextContent("a1 cannot be removed while these depend on it");
	expect(within(alert).getByRole("listitem")).toHaveTextContent("link l1");
	expect(shownNodes(container)).toEqual(["a1", "b1"]);

	graph.links = [];
	fireEvent.click(within(panel).getByRole("button", { name: "Remove node" }));
	expect(within(panel).queryByRole("alert")).toBeNull();
	fireEvent.click(within(panel).getByRole("button", { name: "Remove" }));
	await waitFor(() => expect(shownNodes(container)).toEqual(["b1"]));
	expect(screen.queryByRole("region", { name: "node a1" })).toBeNull();
	expect(deletes).toEqual([
		"/api/v1/nodes/a1/attrs/intended/note",
		"/api/v1/nodes/a1",
		"/api/v1/nodes/a1",
	]);
});

test("the panel removes what a link rides over and shows other errors as they come", async () => {
	const tunnel: GraphLink = {
		...cable,
		id: "t/1",
		layer: "overlay",
		type: "tunnel",
		ridesOver: ["l1"],
	};
	const deletes: string[] = [];
	vi.stubGlobal(
		"fetch",
		vi.fn(async (url: string, init?: RequestInit) => {
			if (init?.method === "DELETE") {
				deletes.push(url);
				if (url.endsWith("/rides-over/l1")) return json({ ...tunnel, ridesOver: [] });
				return json({ error: "save failed" }, 500);
			}
			return json(tunnel);
		}),
	);
	const onRemoved = vi.fn();
	render(<ElementPanel selected={{ kind: "link", id: "t/1" }} onRemoved={onRemoved} />);
	const panel = await screen.findByRole("region", { name: "link t/1" });
	fireEvent.click(
		await within(panel).findByRole("button", { name: "Remove rides over l1" }),
	);
	expect(within(panel).getByRole("alertdialog")).toHaveTextContent(
		"Remove that t/1 rides over l1?",
	);
	fireEvent.click(within(panel).getByRole("button", { name: "Remove" }));
	await waitFor(() =>
		expect(within(panel).queryByText("rides over l1")).toBeNull(),
	);
	expect(deletes).toEqual(["/api/v1/links/t%2F1/rides-over/l1"]);

	fireEvent.click(within(panel).getByRole("button", { name: "Remove link" }));
	fireEvent.click(within(panel).getByRole("button", { name: "Remove" }));
	expect(await within(panel).findByRole("alert")).toHaveTextContent("save failed");
	expect(onRemoved).not.toHaveBeenCalled();
});
