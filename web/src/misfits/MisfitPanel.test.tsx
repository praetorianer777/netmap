import {
	fireEvent,
	render,
	screen,
	waitFor,
	within,
} from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import type { Misfit } from "../api";
import { verifies } from "../test/req";
import { MisfitPanel } from "./MisfitPanel";

afterEach(() => {
	vi.unstubAllGlobals();
});

function json(body: unknown, status = 200): Response {
	return new Response(JSON.stringify(body), {
		status,
		headers: { "Content-Type": "application/json" },
	});
}

const vm: Misfit = {
	kind: "node",
	id: "vm1",
	type: "lab-vm",
	layer: "cloud",
	problems: [{ kind: "undefined-type" }],
};

const box: Misfit = {
	kind: "node",
	id: "box1",
	type: "lab-box",
	layer: "physical",
	problems: [
		{ kind: "layer-mismatch", typeLayer: "l2" },
		{ kind: "missing-required", attribute: "site" },
		{ kind: "undeclared-attribute", attribute: "note" },
	],
};

const cable: Misfit = {
	kind: "link",
	id: "cable1",
	type: "lab-cable",
	layer: "physical",
	problems: [{ kind: "undefined-type" }],
};

const types = {
	layers: [],
	nodeTypes: [
		{ name: "lab-instance", kind: "node", layer: "cloud" },
		{ name: "lab-device", kind: "node", layer: "physical" },
		{ name: "lab-box", kind: "node", layer: "l2" },
	],
	linkTypes: [{ name: "lab-fibre", kind: "link", layer: "physical" }],
};

// fakeServer answers like a server whose types are reloaded right after the
// first read of the list, so that later polls find the misfits; the list
// depends only on what has happened, never on how often it was read.
function fakeServer() {
	const puts: { url: string; body: string }[] = [];
	let reloaded = false;
	vi.stubGlobal(
		"fetch",
		vi.fn(async (url: string, init?: RequestInit) => {
			const method = init?.method ?? "GET";
			if (method === "GET" && url === "/api/v1/misfits") {
				const misfits = !reloaded
					? []
					: puts.length === 0
						? [vm, box, cable]
						: [box, cable];
				reloaded = true;
				return json({ misfits });
			}
			if (method === "GET" && url === "/api/v1/types") return json(types);
			if (method === "PUT" && url === "/api/v1/nodes/box1/type") {
				return json(
					{ error: 'node "box1": missing required attribute: "site"' },
					422,
				);
			}
			if (method === "PUT" && url === "/api/v1/nodes/vm1/type") {
				puts.push({ url, body: init?.body as string });
				return json({
					id: "vm1",
					type: "lab-instance",
					layer: "cloud",
					attrs: [],
					ridesOver: [],
				});
			}
			return json({ error: `unexpected ${method} ${url}` }, 500);
		}),
	);
	return puts;
}

test("elements that no longer fit their types are listed and can be given another type", async (ctx) => {
	verifies(ctx, "NETMAP-R134");
	const puts = fakeServer();
	const onChanged = vi.fn();
	const { container } = render(
		<MisfitPanel pollMs={20} onChanged={onChanged} />,
	);
	expect(container).toBeEmptyDOMElement();

	const summary = await screen.findByText("3 elements do not fit their types");
	fireEvent.click(summary);
	const list = screen.getByRole("list", {
		name: "Elements that do not fit their types",
	});
	expect(
		within(list).getByText("no node type lab-vm is defined"),
	).toBeInTheDocument();
	expect(
		within(list).getByText("is on physical, but lab-box is on l2"),
	).toBeInTheDocument();
	expect(
		within(list).getByText("lacks the required attribute site"),
	).toBeInTheDocument();
	expect(
		within(list).getByText(
			"has the attribute note, which lab-box does not declare",
		),
	).toBeInTheDocument();
	expect(
		within(list).getByText("no link type lab-cable is defined"),
	).toBeInTheDocument();

	const vmChoice = screen.getByLabelText("New type for vm1");
	expect(
		within(vmChoice)
			.getAllByRole("option")
			.map((o) => o.textContent),
	).toEqual(["Choose a node type on cloud", "lab-instance"]);
	const cableChoice = screen.getByLabelText("New type for cable1");
	expect(
		within(cableChoice)
			.getAllByRole("option")
			.map((o) => o.textContent),
	).toEqual(["Choose a link type on physical", "lab-fibre"]);

	const boxForm = screen.getByRole("form", { name: "Give box1 another type" });
	fireEvent.change(within(boxForm).getByLabelText("New type for box1"), {
		target: { value: "lab-device" },
	});
	fireEvent.click(within(boxForm).getByRole("button", { name: "Give type" }));
	expect(await within(boxForm).findByRole("alert")).toHaveTextContent(
		"missing required attribute",
	);
	expect(onChanged).not.toHaveBeenCalled();

	const vmForm = screen.getByRole("form", { name: "Give vm1 another type" });
	fireEvent.change(vmChoice, { target: { value: "lab-instance" } });
	fireEvent.click(within(vmForm).getByRole("button", { name: "Give type" }));
	expect(
		await screen.findByText("2 elements do not fit their types"),
	).toBeInTheDocument();
	await waitFor(() =>
		expect(puts).toEqual([
			{
				url: "/api/v1/nodes/vm1/type",
				body: JSON.stringify({ type: "lab-instance" }),
			},
		]),
	);
	await waitFor(() => expect(onChanged).toHaveBeenCalledOnce());
	expect(screen.queryByText("no node type lab-vm is defined")).toBeNull();
});
