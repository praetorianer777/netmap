import { expect, mapNode, mapReady, test } from "./netmap";

const r116 = { type: "netmap-requirement", description: "NETMAP-R116" };

test("journey: discover simulated SNMP devices and confirm the result", { annotation: r116 }, async ({
	page,
	netmap,
	snmpLab,
}) => {
	// The panel asks for no SNMP port and devices answer on 161, which an
	// unprivileged test cannot bind; the simulated devices share another
	// port, which the request to start the discovery gets added.
	await page.route("**/api/v1/discoveries", async (route) => {
		const req = route.request();
		if (req.method() !== "POST") return route.continue();
		const body = req.postDataJSON() as { snmp: Record<string, unknown> };
		body.snmp.port = snmpLab.port;
		await route.continue({ postData: JSON.stringify(body) });
	});

	await page.goto(await netmap.start());
	await mapReady(page);
	for (const device of snmpLab.devices) {
		await expect(mapNode(page, device)).toHaveCount(0);
	}

	await page.getByRole("button", { name: "Discover" }).click();
	const form = page.getByRole("form", { name: "Discover" });
	await form.getByLabel("Seed addresses").fill(snmpLab.seed);
	await form.getByLabel("SNMP v2c community").fill(snmpLab.community);
	await form.getByRole("button", { name: "Start discovery" }).click();

	const progress = page.getByRole("region", { name: "Discovery progress" });
	await expect(progress.getByRole("status")).toHaveText(
		"Done: 3 of 3 devices visited",
	);
	await expect(
		progress.getByRole("list", { name: "Device errors" }),
	).toHaveCount(0);
	await progress.getByRole("button", { name: "Review import" }).click();

	const preview = page.getByRole("region", { name: "Import preview" });
	await expect(preview).toContainText("router router:core-1.lab");
	await expect(preview).toContainText("switch switch:access-1.lab");
	await expect(preview).toContainText("switch switch:access-2.lab");
	await preview.getByRole("button", { name: "Confirm import" }).click();

	await expect(
		page.getByText("The discovered devices are now in the graph."),
	).toBeVisible();
	await mapReady(page);
	for (const device of snmpLab.devices) {
		await expect(mapNode(page, device)).toBeVisible();
	}
});
