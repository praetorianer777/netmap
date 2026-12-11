import type { Page } from "@playwright/test";
import {
	dragNode,
	expect,
	importCapture,
	mapNode,
	mapReady,
	nodePosition,
	test,
} from "./netmap";

const r116 = { type: "netmap-requirement", description: "NETMAP-R116" };

function nodeIds(page: Page): Promise<string[]> {
	return page
		.locator(".react-flow__node")
		.evaluateAll((els) =>
			els.map((el) => el.getAttribute("data-id") ?? "").sort(),
		);
}

test("journey: restart netmap and find the same graph and positions", { annotation: r116 }, async ({
	page,
	request,
	netmap,
}) => {
	let url = await netmap.start();
	await importCapture(request, url, "lab1/host-02/ip-addr.json", "host-02");
	await importCapture(request, url, "lab1/host-02/lldpctl.json", "host-02");
	await page.goto(url);
	await mapReady(page);

	const host = mapNode(page, "host-02");
	await expect(host).toBeVisible();
	await dragNode(page, host, 150, 90);
	const moved = await nodePosition(host);
	const ids = await nodeIds(page);
	expect(ids).toContain("server:host-02");

	await netmap.stop();
	url = await netmap.start();
	await page.goto(url);
	await mapReady(page);

	await expect(host).toBeVisible();
	expect(await nodeIds(page)).toEqual(ids);
	const after = await nodePosition(host);
	expect(after.x).toBeCloseTo(moved.x, 3);
	expect(after.y).toBeCloseTo(moved.y, 3);
});
