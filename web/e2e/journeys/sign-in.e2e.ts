import { request as requests } from "@playwright/test";
import {
	expect,
	importCapture,
	lanAddress,
	mapNode,
	mapReady,
	test,
} from "./netmap";

const r116 = { type: "netmap-requirement", description: "NETMAP-R116" };

test("journey: sign in when netmap listens beyond the local machine", { annotation: r116 }, async ({
	page,
	netmap,
}) => {
	const lan = lanAddress();
	expect(
		lan,
		"this machine has an IPv4 address other machines can reach",
	).toBeDefined();
	await netmap.addUser("operator", "journey-password-1");
	const url = await netmap.start(lan);
	expect(url).toContain(lan);

	const api = await requests.newContext();
	try {
		expect((await api.get(`${url}/api/v1/graph`)).status()).toBe(401);
		const signedIn = await api.post(`${url}/api/v1/session`, {
			data: { name: "operator", password: "journey-password-1" },
		});
		expect(signedIn.status()).toBe(200);
		await importCapture(api, url, "lab1/host-02/ip-addr.json", "host-02");
	} finally {
		await api.dispose();
	}

	await page.goto(url);
	const form = page.getByRole("form", { name: "Sign in" });
	await expect(form).toBeVisible();
	await expect(page.locator(".react-flow")).toHaveCount(0);
	await expect(page.getByText("host-02")).toHaveCount(0);

	await form.getByLabel("Name").fill("operator");
	await form.getByLabel("Password").fill("wrong-password");
	await form.getByRole("button", { name: "Sign in" }).click();
	await expect(form.getByRole("alert")).toBeVisible();
	await expect(page.locator(".react-flow")).toHaveCount(0);

	await form.getByLabel("Password").fill("journey-password-1");
	await form.getByRole("button", { name: "Sign in" }).click();
	await expect(form).toHaveCount(0);
	await mapReady(page);
	await expect(mapNode(page, "host-02")).toBeVisible();
	await expect(page.getByRole("button", { name: "Sign out" })).toBeVisible();
});
