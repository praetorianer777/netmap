import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import type { Graph, GraphNode, Location } from "../api";
import { verifies } from "../test/req";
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
		],
	};
}

const graph: Graph = {
	nodes: [node("a1"), node("b1")],
	links: [],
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

test("creating a location and placing a node shows them on the map", async (ctx) => {
	verifies(ctx, "NETMAP-R104");
	const locations: Location[] = [{ id: "eu", name: "Europe", level: "region" }];
	const requests: { method: string; url: string; body: unknown }[] = [];
	vi.stubGlobal(
		"fetch",
		vi.fn(async (url: string, init?: RequestInit) => {
			const method = init?.method ?? "GET";
			if (method !== "GET") {
				requests.push({ method, url, body: JSON.parse(String(init?.body)) });
			}
			if (method === "POST" && url === "/api/v1/locations") {
				const { name } = JSON.parse(String(init?.body)) as { name: string };
				if (name === "Taken") {
					return json({ error: "location \"x\": invalid parent" }, 409);
				}
				return json(
					{ id: "frankfurt-1", name, level: "site", parent: "eu" },
					201,
				);
			}
			if (method === "PUT" && url === "/api/v1/nodes/a1/location") {
				return json({ ...node("a1"), location: "frankfurt-1" });
			}
			if (url === "/api/v1/nodes/a1") return json(node("a1"));
			if (url.endsWith("/locations")) return json({ locations });
			if (url.endsWith("/positions")) return json({ positions: {} });
			return json(graph);
		}),
	);

	const { container } = render(
		<div style={{ width: 1000, height: 600 }}>
			<LayeredMap />
		</div>,
	);

	const create = await screen.findByRole("form", { name: "New location" });
	expect(within(create).getByLabelText("Parent (region)")).toHaveValue("eu");
	fireEvent.change(within(create).getByLabelText("Name"), {
		target: { value: "Taken" },
	});
	fireEvent.click(within(create).getByRole("button", { name: "Create" }));
	expect(await within(create).findByRole("alert")).toHaveTextContent(
		"invalid parent",
	);

	fireEvent.change(within(create).getByLabelText("Name"), {
		target: { value: "Frankfurt 1" },
	});
	fireEvent.click(within(create).getByRole("button", { name: "Create" }));
	const collapseFra = await screen.findByRole("checkbox", {
		name: "Collapse site Frankfurt 1",
	});
	expect(requests[1]).toEqual({
		method: "POST",
		url: "/api/v1/locations",
		body: { name: "Frankfurt 1", level: "site", parent: "eu" },
	});
	expect(within(create).queryByRole("alert")).toBeNull();

	const place = screen.getByRole("form", { name: "Place node" });
	expect(within(place).getByText("Select a node on the map.")).toBeVisible();
	await waitFor(() => expect(shownNodes(container)).toEqual(["a1", "b1"]));
	fireEvent.click(container.querySelector('.react-flow__node[data-id="a1"]')!);
	const target = await within(place).findByLabelText("Put a1 in");
	fireEvent.change(target, { target: { value: "frankfurt-1" } });
	fireEvent.click(within(place).getByRole("button", { name: "Place" }));
	await waitFor(() =>
		expect(requests[2]).toEqual({
			method: "PUT",
			url: "/api/v1/nodes/a1/location",
			body: { location: "frankfurt-1" },
		}),
	);

	fireEvent.click(collapseFra);
	await waitFor(() =>
		expect(shownNodes(container)).toEqual(["b1", "site:frankfurt-1"]),
	);
	expect(
		container.querySelector('.react-flow__node[data-id="site:frankfurt-1"]'),
	).toHaveTextContent("Frankfurt 1");
});

test("the parent list offers only locations one level up", async () => {
	const locations: Location[] = [
		{ id: "eu", name: "Europe", level: "region" },
		{ id: "fra1", name: "Frankfurt 1", level: "site", parent: "eu" },
		{ id: "fra1-b1", level: "building", parent: "fra1" },
	];
	vi.stubGlobal(
		"fetch",
		vi.fn(async (url: string) =>
			url.endsWith("/locations")
				? json({ locations })
				: url.endsWith("/positions")
					? json({ positions: {} })
					: json(graph),
		),
	);
	render(
		<div style={{ width: 1000, height: 600 }}>
			<LayeredMap />
		</div>,
	);
	const create = await screen.findByRole("form", { name: "New location" });
	fireEvent.change(within(create).getByLabelText("Level"), {
		target: { value: "room" },
	});
	const parent = within(create).getByLabelText("Parent (building)");
	expect(
		within(parent)
			.getAllByRole("option")
			.map((o) => o.textContent),
	).toEqual(["fra1-b1"]);

	fireEvent.change(within(create).getByLabelText("Level"), {
		target: { value: "region" },
	});
	expect(within(create).queryByLabelText(/Parent/)).toBeNull();

	fireEvent.change(within(create).getByLabelText("Level"), {
		target: { value: "rack" },
	});
	expect(within(create).getByText("Create a room first: a rack belongs in one.")).toBeVisible();
	fireEvent.change(within(create).getByLabelText("Name"), {
		target: { value: "Rack A" },
	});
	expect(within(create).getByRole("button", { name: "Create" })).toBeDisabled();
});
