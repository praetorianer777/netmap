import {
	fireEvent,
	render,
	screen,
	waitFor,
	within,
} from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import type { Preview } from "../api";
import { verifies } from "../test/req";
import { ImportForm } from "./ImportForm";

const netplan = "network:\n  version: 2\n  ethernets:\n    eth0: {}\n";

afterEach(() => {
	vi.unstubAllGlobals();
});

const twoHosts: Preview = {
	nodes: [
		{
			action: "add",
			id: "host:web01",
			from: "web01",
			type: "host",
			layer: "l3",
			values: [],
		},
		{
			action: "add",
			id: "interface:web01/eth0",
			from: "eth0",
			type: "interface",
			layer: "l2",
			values: [],
		},
	],
	links: [],
	ridesOver: [],
};

/** Answers like the API: a netplan input without host gets 422 host_needed. */
function fakeServer(preview: Preview = twoHosts) {
	const posts: FormData[] = [];
	const confirmed: string[] = [];
	const discarded: string[] = [];
	const fetchMock = vi.fn(
		async (input: RequestInfo | URL, init?: RequestInit) => {
			const url = String(input);
			if (init?.method === "POST" && url === "/api/v1/imports") {
				const form = init.body as FormData;
				posts.push(form);
				const host = form.get("host");
				if (typeof host !== "string" || host === "") {
					return new Response(
						JSON.stringify({
							error: "the input does not name its host; supply the host's name",
							code: "host_needed",
						}),
						{ status: 422, headers: { "Content-Type": "application/json" } },
					);
				}
				return new Response(
					JSON.stringify({
						id: "imp-1",
						importer: "netplan",
						source: "importer:netplan",
						preview,
					}),
					{ status: 201, headers: { "Content-Type": "application/json" } },
				);
			}
			if (init?.method === "POST" && url === "/api/v1/imports/imp-1/confirm") {
				confirmed.push("imp-1");
				return new Response(null, { status: 204 });
			}
			if (init?.method === "DELETE" && url === "/api/v1/imports/imp-1") {
				discarded.push("imp-1");
				return new Response(null, { status: 204 });
			}
			return new Response(JSON.stringify({ error: "no such route" }), {
				status: 404,
			});
		},
	);
	vi.stubGlobal("fetch", fetchMock);
	return { posts, confirmed, discarded };
}

test("asks for the host's name when the input names none and imports with it", async (ctx) => {
	verifies(ctx, "NETMAP-R82");
	const server = fakeServer();
	const onConfirmed = vi.fn();
	render(<ImportForm onConfirmed={onConfirmed} />);

	expect(screen.queryByLabelText("Host name")).not.toBeInTheDocument();
	fireEvent.change(screen.getByLabelText("Paste an input"), {
		target: { value: netplan },
	});
	fireEvent.click(screen.getByRole("button", { name: "Import" }));

	const hostField = await screen.findByLabelText("Host name");
	expect(screen.getByRole("alert")).toHaveTextContent("does not name its host");
	expect(server.posts).toHaveLength(1);
	expect(server.posts[0]?.get("host")).toBeNull();

	fireEvent.click(screen.getByRole("button", { name: "Import" }));
	expect(screen.getByRole("alert")).toHaveTextContent(
		"Enter the name of the host",
	);
	expect(server.posts).toHaveLength(1);

	fireEvent.change(hostField, { target: { value: " web01 " } });
	fireEvent.click(screen.getByRole("button", { name: "Import" }));

	await screen.findByRole("region", { name: "Import preview" });
	expect(server.posts).toHaveLength(2);
	expect(server.posts[1]?.get("host")).toBe("web01");
	expect(server.posts[1]?.get("text")).toBe(netplan);
	expect(screen.getByText(/2 nodes and 0 links/)).toBeInTheDocument();

	fireEvent.click(screen.getByRole("button", { name: "Confirm" }));
	await waitFor(() => expect(onConfirmed).toHaveBeenCalledOnce());
	expect(server.confirmed).toEqual(["imp-1"]);
	expect(screen.queryByLabelText("Host name")).not.toBeInTheDocument();
});

test("names every tied importer and imports with the one the user chooses", async (ctx) => {
	verifies(ctx, "NETMAP-R81");
	const posts: FormData[] = [];
	vi.stubGlobal(
		"fetch",
		vi.fn(async (_input: RequestInfo | URL, init?: RequestInit) => {
			const form = init?.body as FormData;
			posts.push(form);
			const format = form.get("format");
			if (typeof format !== "string" || format === "") {
				return new Response(
					JSON.stringify({
						error:
							"several importers recognise the input equally well: alpha, beta",
						code: "importer_needed",
						candidates: ["alpha", "beta"],
					}),
					{ status: 409, headers: { "Content-Type": "application/json" } },
				);
			}
			return new Response(
				JSON.stringify({
					id: "imp-1",
					importer: format,
					source: `importer:${format}`,
					preview: twoHosts,
				}),
				{ status: 201, headers: { "Content-Type": "application/json" } },
			);
		}),
	);
	render(<ImportForm />);
	fireEvent.change(screen.getByLabelText("Paste an input"), {
		target: { value: "ambiguous" },
	});
	fireEvent.click(screen.getByRole("button", { name: "Import" }));

	const group = await screen.findByRole("group", { name: "Importer" });
	expect(screen.getByRole("alert")).toHaveTextContent("alpha, beta");
	expect(
		within(group)
			.getAllByRole("radio")
			.map((r) => (r as HTMLInputElement).value),
	).toEqual(["alpha", "beta"]);
	expect(posts[0]?.get("format")).toBeNull();

	fireEvent.click(screen.getByRole("button", { name: "Import" }));
	expect(screen.getByRole("alert")).toHaveTextContent("Choose the importer");
	expect(posts).toHaveLength(1);

	fireEvent.click(within(group).getByLabelText("beta"));
	fireEvent.click(screen.getByRole("button", { name: "Import" }));

	await screen.findByRole("region", { name: "Import preview" });
	expect(posts).toHaveLength(2);
	expect(posts[1]?.get("format")).toBe("beta");
	expect(screen.getByText(/Read by beta/)).toBeInTheDocument();
});

test("shows other API errors without asking for a host", async () => {
	const fetchMock = vi.fn(
		async () =>
			new Response(
				JSON.stringify({ error: "invalid netplan: no top-level network" }),
				{
					status: 400,
					headers: { "Content-Type": "application/json" },
				},
			),
	);
	vi.stubGlobal("fetch", fetchMock);
	render(<ImportForm />);
	fireEvent.change(screen.getByLabelText("Paste an input"), {
		target: { value: "other: 1" },
	});
	fireEvent.click(screen.getByRole("button", { name: "Import" }));
	expect(await screen.findByRole("alert")).toHaveTextContent("invalid netplan");
	expect(screen.queryByLabelText("Host name")).not.toBeInTheDocument();
});

const everyKindOfChange: Preview = {
	nodes: [
		{
			action: "add",
			id: "host:web01",
			from: "web01",
			type: "host",
			layer: "l3",
			values: [
				{
					action: "add",
					name: "hostname",
					state: "observed",
					new: { value: "web01", source: "importer:netplan" },
				},
			],
		},
		{
			action: "change",
			id: "interface:web01/eth0",
			from: "eth0",
			type: "interface",
			layer: "l2",
			values: [
				{
					action: "change",
					name: "mtu",
					state: "intended",
					old: { value: "1500", source: "importer:iproute2" },
					new: { value: "9000", source: "importer:netplan" },
				},
				{
					action: "change-source",
					name: "mac",
					state: "observed",
					old: { value: "52:54:00:12:34:56", source: "importer:lldpd" },
					new: { value: "52:54:00:12:34:56", source: "importer:netplan" },
				},
				{
					action: "remove",
					name: "description",
					state: "intended",
					old: { value: "uplink", source: "person:alice" },
				},
			],
		},
		{
			action: "remove",
			id: "interface:web01/eth9",
			from: "eth9",
			type: "interface",
			layer: "l2",
			values: [],
		},
	],
	links: [
		{
			action: "add",
			id: "ip-link:web01/eth0",
			from: "eth0-ip",
			type: "ip-link",
			layer: "l3",
			a: "host:web01",
			b: "interface:web01/eth0",
			values: [
				{
					action: "add",
					name: "address",
					state: "intended",
					new: { value: "10.0.0.5/24", source: "importer:netplan" },
				},
			],
		},
	],
	ridesOver: [
		{
			action: "add",
			upper: "ip-link:web01/eth0",
			lower: "interface:web01/eth0",
		},
	],
};

test("the import preview lists every change before confirming", async (ctx) => {
	verifies(ctx, "NETMAP-R108");
	const server = fakeServer(everyKindOfChange);
	const onConfirmed = vi.fn();
	render(<ImportForm onConfirmed={onConfirmed} />);

	fireEvent.change(screen.getByLabelText("Paste an input"), {
		target: { value: netplan },
	});
	fireEvent.click(screen.getByRole("button", { name: "Import" }));
	const hostField = await screen.findByLabelText("Host name");
	fireEvent.change(hostField, { target: { value: "web01" } });
	fireEvent.click(screen.getByRole("button", { name: "Import" }));

	const preview = await screen.findByRole("region", {
		name: "Import preview",
	});
	expect(preview).toHaveTextContent("Nothing changes until you confirm");

	const nodes = within(preview).getByRole("list", { name: "Nodes" });
	const host = within(nodes).getByRole("listitem", {
		name: "Add host host:web01",
	});
	expect(host).toHaveTextContent(
		"hostname (observed): web01 from importer:netplan",
	);
	const eth0 = within(nodes).getByRole("listitem", {
		name: "Change interface interface:web01/eth0",
	});
	const eth0Values = within(eth0).getAllByRole("listitem");
	expect(eth0Values.map((li) => li.textContent)).toEqual([
		"Change mtu (intended): 1500 → 9000 from importer:netplan",
		"Change source mac (observed): 52:54:00:12:34:56, source importer:lldpd → importer:netplan",
		"Remove description (intended): uplink from person:alice",
	]);
	within(nodes).getByRole("listitem", {
		name: "Remove interface interface:web01/eth9",
	});

	const links = within(preview).getByRole("list", { name: "Links" });
	const link = within(links).getByRole("listitem", {
		name: "Add ip-link ip-link:web01/eth0",
	});
	expect(link).toHaveTextContent(
		"between host:web01 and interface:web01/eth0",
	);
	expect(link).toHaveTextContent(
		"address (intended): 10.0.0.5/24 from importer:netplan",
	);

	const rides = within(preview).getByRole("list", { name: "Rides over" });
	within(rides).getByRole("listitem", {
		name: "Add ip-link:web01/eth0 rides over interface:web01/eth0",
	});

	expect(server.confirmed).toEqual([]);
	expect(onConfirmed).not.toHaveBeenCalled();

	fireEvent.click(within(preview).getByRole("button", { name: "Confirm" }));
	await waitFor(() => expect(onConfirmed).toHaveBeenCalledOnce());
	expect(server.confirmed).toEqual(["imp-1"]);
	expect(server.discarded).toEqual([]);
	expect(
		screen.queryByRole("region", { name: "Import preview" }),
	).not.toBeInTheDocument();
});

test("the preview of an uploaded file applies nothing when discarded", async (ctx) => {
	verifies(ctx, "NETMAP-R108");
	const server = fakeServer();
	const onConfirmed = vi.fn();
	render(<ImportForm onConfirmed={onConfirmed} />);

	const file = new File([netplan], "50-cloud-init.yaml", {
		type: "application/yaml",
	});
	fireEvent.change(screen.getByLabelText("or upload a file"), {
		target: { files: [file] },
	});
	fireEvent.click(screen.getByRole("button", { name: "Import" }));
	fireEvent.change(await screen.findByLabelText("Host name"), {
		target: { value: "web01" },
	});
	fireEvent.click(screen.getByRole("button", { name: "Import" }));

	const preview = await screen.findByRole("region", {
		name: "Import preview",
	});
	expect(server.posts[1]?.get("file")).toBeInstanceOf(File);
	const nodes = within(preview).getByRole("list", { name: "Nodes" });
	expect(
		within(nodes)
			.getAllByRole("listitem")
			.map((li) => li.getAttribute("aria-label")),
	).toEqual(["Add host host:web01", "Add interface interface:web01/eth0"]);

	fireEvent.click(within(preview).getByRole("button", { name: "Discard" }));
	await waitFor(() =>
		expect(
			screen.queryByRole("region", { name: "Import preview" }),
		).not.toBeInTheDocument(),
	);
	expect(server.discarded).toEqual(["imp-1"]);
	expect(server.confirmed).toEqual([]);
	expect(onConfirmed).not.toHaveBeenCalled();
});

test("says so when an import would change nothing", async () => {
	fakeServer({ nodes: [], links: [], ridesOver: [] });
	render(<ImportForm />);
	fireEvent.change(screen.getByLabelText("Paste an input"), {
		target: { value: netplan },
	});
	fireEvent.click(screen.getByRole("button", { name: "Import" }));
	fireEvent.change(await screen.findByLabelText("Host name"), {
		target: { value: "web01" },
	});
	fireEvent.click(screen.getByRole("button", { name: "Import" }));
	expect(
		await screen.findByText("This import changes nothing in the map."),
	).toBeInTheDocument();
});

test("sends the network the user names, and none when left blank", async (ctx) => {
	verifies(ctx, "NETMAP-R137");
	const server = fakeServer();
	render(<ImportForm />);

	fireEvent.change(screen.getByLabelText("Paste an input"), {
		target: { value: netplan },
	});
	fireEvent.change(screen.getByLabelText("Network (optional)"), {
		target: { value: " site-a " },
	});
	fireEvent.click(screen.getByRole("button", { name: "Import" }));
	fireEvent.change(await screen.findByLabelText("Host name"), {
		target: { value: "web01" },
	});
	fireEvent.click(screen.getByRole("button", { name: "Import" }));
	await screen.findByRole("region", { name: "Import preview" });
	expect(server.posts[1]?.get("network")).toBe("site-a");

	fireEvent.click(screen.getByRole("button", { name: "Discard" }));
	await screen.findByRole("form", { name: "Import" });
	expect(screen.getByLabelText("Network (optional)")).toHaveValue("");
	fireEvent.change(screen.getByLabelText("Paste an input"), {
		target: { value: netplan },
	});
	fireEvent.click(screen.getByRole("button", { name: "Import" }));
	await waitFor(() => expect(server.posts).toHaveLength(3));
	expect(server.posts[2]?.get("network")).toBeNull();
});
