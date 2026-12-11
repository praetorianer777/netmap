import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { verifies } from "../test/req";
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
