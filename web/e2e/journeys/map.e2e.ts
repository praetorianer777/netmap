import {
	dragNode,
	expect,
	importCapture,
	mapNode,
	mapNodeWith,
	mapReady,
	nodePosition,
	test,
} from "./netmap";

const r116 = { type: "netmap-requirement", description: "NETMAP-R116" };

test("journey: switch layers, select a node, collapse a site and move a node", { annotation: r116 }, async ({
	page,
	request,
	netmap,
}) => {
	const url = await netmap.start();
	await importCapture(request, url, "lab1/host-02/ip-addr.json", "host-02");
	await page.goto(url);
	await mapReady(page);

	const host = mapNode(page, "host-02");
	const address = await mapNodeWith(
		page,
		request,
		url,
		"ip-address",
		"address",
		"10.168.92.30",
	);
	await expect(host).toBeVisible();
	await expect(address).toBeVisible();

	const l3 = page.getByRole("checkbox", { name: "l3" });
	await l3.uncheck();
	await expect(address).toBeHidden();
	await expect(host).toBeVisible();
	await l3.check();
	await expect(address).toBeVisible();

	const place = page.getByRole("form", { name: "Place node" });
	await expect(place).toContainText("Select a node on the map.");
	await host.click();
	await expect(host).toHaveClass(/\bselected\b/);
	await expect(place).toContainText("Create a location first.");

	const create = page.getByRole("form", { name: "New location" });
	await create.getByLabel("Name").fill("Lab");
	await create.getByLabel("Level").selectOption("region");
	await create.getByRole("button", { name: "Create" }).click();
	await expect(create.getByLabel("Name")).toHaveValue("");
	await create.getByLabel("Name").fill("Server room");
	await create.getByLabel("Level").selectOption("site");
	await expect(create.getByLabel("Parent (region)")).toHaveValue(/.+/);
	await create.getByRole("button", { name: "Create" }).click();

	await place
		.getByLabel("Put server:host-02 in")
		.selectOption({ label: "Server room (site)" });
	await place.getByRole("button", { name: "Place" }).click();

	const collapse = page.getByRole("checkbox", {
		name: "Collapse site Server room",
	});
	await collapse.check();
	await expect(mapNode(page, "Server room")).toBeVisible();
	await expect(host).toHaveCount(0);
	await collapse.uncheck();
	await expect(mapNode(page, "Server room")).toHaveCount(0);
	await expect(host).toBeVisible();

	const before = await nodePosition(host);
	await dragNode(page, host, 120, 60);
	const after = await nodePosition(host);
	expect(after.x).toBeGreaterThan(before.x);
	expect(after.y).toBeGreaterThan(before.y);
});
