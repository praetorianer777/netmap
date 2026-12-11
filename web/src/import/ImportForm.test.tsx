import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { verifies } from "../test/req";
import { ImportForm } from "./ImportForm";

const netplan = "network:\n  version: 2\n  ethernets:\n    eth0: {}\n";

afterEach(() => {
	vi.unstubAllGlobals();
});

/** Answers like the API: a netplan input without host gets 422 host_needed. */
function fakeServer() {
	const posts: FormData[] = [];
	const confirmed: string[] = [];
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
						preview: { nodes: [{}, {}], links: [], ridesOver: [] },
					}),
					{ status: 201, headers: { "Content-Type": "application/json" } },
				);
			}
			if (init?.method === "POST" && url === "/api/v1/imports/imp-1/confirm") {
				confirmed.push("imp-1");
				return new Response(null, { status: 204 });
			}
			return new Response(JSON.stringify({ error: "no such route" }), {
				status: 404,
			});
		},
	);
	vi.stubGlobal("fetch", fetchMock);
	return { posts, confirmed };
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
