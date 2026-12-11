import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { verifies } from "../test/req";
import { useState } from "react";
import { SignInGate } from "./SignInGate";

afterEach(() => {
	vi.unstubAllGlobals();
});

function json(body: unknown, status = 200): Response {
	return new Response(JSON.stringify(body), {
		status,
		headers: { "Content-Type": "application/json" },
	});
}

function app() {
	return (
		<SignInGate>
			{(session, signOut) => (
				<div>
					<p>map for {session.name ?? "everyone"}</p>
					<button type="button" onClick={signOut}>
						Sign out
					</button>
				</div>
			)}
		</SignInGate>
	);
}

test("without a session the app shows only the sign-in form, and signing in shows the map", async (ctx) => {
	verifies(ctx, "NETMAP-R111");
	let signedIn = false;
	const posted: unknown[] = [];
	vi.stubGlobal(
		"fetch",
		vi.fn(async (url: string, init?: RequestInit) => {
			const method = init?.method ?? "GET";
			expect(url).toBe("/api/v1/session");
			if (method === "POST") {
				const body = JSON.parse(String(init?.body)) as { name: string; password: string };
				posted.push(body);
				if (body.password !== "correct horse battery") {
					return json({ error: "wrong name or password" }, 401);
				}
				signedIn = true;
				return json({ name: body.name, signInRequired: true });
			}
			if (method === "DELETE") {
				signedIn = false;
				return new Response(null, { status: 204 });
			}
			return signedIn
				? json({ name: "alice", signInRequired: true })
				: json({ error: "sign in first" }, 401);
		}),
	);

	render(app());
	const form = await screen.findByRole("form", { name: "Sign in" });
	expect(form).toBeInTheDocument();
	expect(screen.queryByText(/map for/)).not.toBeInTheDocument();

	fireEvent.change(screen.getByLabelText("Name"), { target: { value: "alice" } });
	fireEvent.change(screen.getByLabelText("Password"), { target: { value: "guess" } });
	fireEvent.click(screen.getByRole("button", { name: "Sign in" }));
	expect(await screen.findByRole("alert")).toHaveTextContent("Wrong name or password.");
	expect(screen.getByLabelText("Password")).toHaveValue("");
	expect(screen.queryByText(/map for/)).not.toBeInTheDocument();

	fireEvent.change(screen.getByLabelText("Password"), {
		target: { value: "correct horse battery" },
	});
	fireEvent.click(screen.getByRole("button", { name: "Sign in" }));
	expect(await screen.findByText("map for alice")).toBeInTheDocument();
	expect(posted).toEqual([
		{ name: "alice", password: "guess" },
		{ name: "alice", password: "correct horse battery" },
	]);

	fireEvent.click(screen.getByRole("button", { name: "Sign out" }));
	await screen.findByRole("form", { name: "Sign in" });
	await waitFor(() => expect(signedIn).toBe(false));
});

test("on the local machine the app shows without signing in", async () => {
	vi.stubGlobal(
		"fetch",
		vi.fn(async () => json({ signInRequired: false })),
	);
	render(app());
	expect(await screen.findByText("map for everyone")).toBeInTheDocument();
	expect(screen.queryByRole("form", { name: "Sign in" })).not.toBeInTheDocument();
});

test("when the session question fails otherwise than with 401 the app still shows", async () => {
	vi.stubGlobal(
		"fetch",
		vi.fn(async () => new Response("proxy error", { status: 502 })),
	);
	render(app());
	expect(await screen.findByText("map for everyone")).toBeInTheDocument();
	expect(screen.queryByRole("form", { name: "Sign in" })).not.toBeInTheDocument();
});

function ViewWithState() {
	const [view, setView] = useState("overview");
	const [error, setError] = useState<string>();
	return (
		<div>
			<p>view {view}</p>
			<button type="button" onClick={() => setView("rack 7")}>
				Open rack 7
			</button>
			<button
				type="button"
				onClick={() => {
					fetch("/api/v1/graph")
						.then((res) => setError(res.ok ? undefined : `graph ${res.status}`))
						.catch(() => {});
				}}
			>
				Reload graph
			</button>
			{error && <p>{error}</p>}
		</div>
	);
}

test("a 401 after signing in shows the sign-in form, and signing in returns to the same view", async (ctx) => {
	verifies(ctx, "NETMAP-R124");
	let signedIn = true;
	const server = vi.fn(async (url: string, init?: RequestInit) => {
		const method = init?.method ?? "GET";
		if (url === "/api/v1/session" && method === "POST") {
			const body = JSON.parse(String(init?.body)) as {
				name: string;
				password: string;
			};
			if (body.password !== "correct horse battery") {
				return json({ error: "wrong name or password" }, 401);
			}
			signedIn = true;
			return json({ name: body.name, signInRequired: true });
		}
		if (!signedIn) return json({ error: "sign in first" }, 401);
		if (url === "/api/v1/session")
			return json({ name: "alice", signInRequired: true });
		return json({ nodes: [], links: [] });
	});
	vi.stubGlobal("fetch", server);

	render(<SignInGate>{() => <ViewWithState />}</SignInGate>);
	fireEvent.click(await screen.findByRole("button", { name: "Open rack 7" }));
	expect(screen.getByText("view rack 7")).toBeInTheDocument();
	fireEvent.click(screen.getByRole("button", { name: "Reload graph" }));
	await waitFor(() => expect(server).toHaveBeenCalledTimes(2));
	expect(
		screen.queryByRole("form", { name: "Sign in" }),
	).not.toBeInTheDocument();

	signedIn = false;
	fireEvent.click(screen.getByRole("button", { name: "Reload graph" }));
	expect(
		await screen.findByRole("form", { name: "Sign in" }),
	).toBeInTheDocument();
	expect(screen.getByText(/session has ended/)).toBeInTheDocument();

	fireEvent.change(screen.getByLabelText("Name"), {
		target: { value: "alice" },
	});
	fireEvent.change(screen.getByLabelText("Password"), {
		target: { value: "guess" },
	});
	fireEvent.click(screen.getByRole("button", { name: "Sign in" }));
	expect(await screen.findByRole("alert")).toHaveTextContent(
		"Wrong name or password.",
	);
	expect(screen.getByRole("form", { name: "Sign in" })).toBeInTheDocument();

	fireEvent.change(screen.getByLabelText("Password"), {
		target: { value: "correct horse battery" },
	});
	fireEvent.click(screen.getByRole("button", { name: "Sign in" }));
	await waitFor(() =>
		expect(
			screen.queryByRole("form", { name: "Sign in" }),
		).not.toBeInTheDocument(),
	);
	expect(screen.getByText("view rack 7")).toBeInTheDocument();

	fireEvent.click(screen.getByRole("button", { name: "Reload graph" }));
	await waitFor(() =>
		expect(screen.queryByText("graph 401")).not.toBeInTheDocument(),
	);
	expect(
		screen.queryByRole("form", { name: "Sign in" }),
	).not.toBeInTheDocument();
});

test("without sign-in a 401 from the API does not show the sign-in form", async () => {
	vi.stubGlobal(
		"fetch",
		vi.fn(async (url: string) =>
			url === "/api/v1/session"
				? json({ signInRequired: false })
				: json({ error: "no" }, 401),
		),
	);
	render(<SignInGate>{() => <ViewWithState />}</SignInGate>);
	fireEvent.click(await screen.findByRole("button", { name: "Reload graph" }));
	expect(await screen.findByText("graph 401")).toBeInTheDocument();
	expect(
		screen.queryByRole("form", { name: "Sign in" }),
	).not.toBeInTheDocument();
});
