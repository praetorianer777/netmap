import { expect, test, type Page } from "@playwright/test";
import { pan, probe, record, zoomTo } from "./frames";
import { generateGraph } from "./graph";

const NODES = 5000;
const LINKS = 10000;
const MIN_FPS = 30;
const LABEL_ZOOM = 0.5;
// Set NETMAP_CPU_SLOWDOWN to run the page that many times slower, to see how
// the map keeps up on a slower machine than the one running the test.
declare global {
	interface Window {
		netmapViewportMoves?: number;
	}
}

const CPU_SLOWDOWN = Number(process.env.NETMAP_CPU_SLOWDOWN ?? 1);

function nodeTransform(page: Page, id: string) {
	return page
		.locator(`.react-flow__node[data-id="${id}"]`)
		.evaluate((el) => (el as HTMLElement).style.transform);
}

test("pans a zoomed-in map of 5,000 nodes and 10,000 links at 30 frames per second or more with labels, dragging and link selection working", async ({
	page,
}) => {
	test.info().annotations.push({
		type: "netmap-requirement",
		description: "NETMAP-R107",
	});
	const graph = generateGraph(NODES, LINKS);
	const body = JSON.stringify(graph);
	await page.route("**/api/v1/graph", (route) =>
		route.fulfill({ status: 200, contentType: "application/json", body }),
	);
	await page.route("**/api/v1/locations", (route) =>
		route.fulfill({ json: { locations: [] } }),
	);
	await page.route("**/api/v1/positions", (route) =>
		route.request().method() === "GET"
			? route.fulfill({ json: { positions: {} } })
			: route.fulfill({ status: 204 }),
	);
	await page.addInitScript(probe);

	await page.goto("/");
	await page.waitForFunction(
		() => window.netmapDrawnAt !== undefined,
		undefined,
		{ timeout: 60_000 },
	);
	await zoomTo(page, LABEL_ZOOM);
	await expect(page.getByTestId("map-overview")).toHaveCount(0);

	if (CPU_SLOWDOWN > 1) {
		const cdp = await page.context().newCDPSession(page);
		await cdp.send("Emulation.setCPUThrottlingRate", { rate: CPU_SLOWDOWN });
		test.info().annotations.push({
			type: "cpu-slowdown",
			description: String(CPU_SLOWDOWN),
		});
	}

	// Panned through the minimap, as map-size does, which moves the map
	// fastest and so brings the most nodes and links into view per frame.
	const minimap = page.locator(".react-flow__minimap");
	await expect(minimap).toBeVisible();
	const box = (await minimap.boundingBox())!;
	await page.evaluate(() => {
		const viewport = document.querySelector(".react-flow__viewport")!;
		window.netmapViewportMoves = 0;
		new MutationObserver(() => window.netmapViewportMoves!++).observe(
			viewport,
			{ attributes: true },
		);
	});
	const panned = await pan(
		page,
		{ x: box.x + box.width / 2, y: box.y + box.height / 2 },
		15,
	);
	expect(
		await page.evaluate(() => window.netmapViewportMoves),
		"times the map moved while panning",
	).toBeGreaterThan(10);
	record("pan-zoomed-in", panned);
	expect
		.soft(panned.fps, "frames per second while panning the zoomed-in map")
		.toBeGreaterThanOrEqual(MIN_FPS);

	const id = await page.evaluate(() => {
		for (const el of document.querySelectorAll<HTMLElement>(
			".react-flow__node",
		)) {
			const r = el.getBoundingClientRect();
			if (
				document
					.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2)
					?.closest(".react-flow__node") === el
			)
				return el.dataset.id;
		}
		return undefined;
	});
	expect(id, "a node in view that is not covered").toBeDefined();
	const node = page.locator(`.react-flow__node[data-id="${id}"]`);
	const named = graph.nodes.find((n) => n.id === id)!;
	await expect(node).toContainText(named.attrs[0]!.value!);
	await expect(node).toContainText(`${named.type} · ${named.layer}`);

	const before = await nodeTransform(page, id!);
	const at = (await node.boundingBox())!;
	await page.mouse.move(at.x + at.width / 2, at.y + at.height / 2);
	await page.mouse.down();
	await page.mouse.move(at.x + at.width / 2 + 20, at.y + at.height / 2 + 15, {
		steps: 5,
	});
	await page.mouse.move(at.x + at.width / 2 + 40, at.y + at.height / 2 + 30, {
		steps: 5,
	});
	await page.mouse.up();
	await expect.poll(() => nodeTransform(page, id!)).not.toBe(before);

	const link = await page.evaluate(
		(links) => {
			const pane = document
				.querySelector(".react-flow__pane")!
				.getBoundingClientRect();
			const rect = (id: string) =>
				document
					.querySelector(`.react-flow__node[data-id="${id}"]`)
					?.getBoundingClientRect();
			for (const l of links) {
				const a = rect(l.a);
				const b = rect(l.b);
				if (!a || !b || Math.abs(b.top - a.bottom) < 40) continue;
				const x = (a.left + a.right + b.left + b.right) / 4;
				const y = (a.bottom + b.top) / 2;
				if (x < pane.left || x > pane.right || y < pane.top || y > pane.bottom)
					continue;
				if (
					document
						.elementFromPoint(x, y)
						?.classList.contains("react-flow__pane")
				)
					return { id: l.id, x, y };
			}
			return undefined;
		},
		graph.links.map((l) => ({ id: l.id, a: l.a, b: l.b })),
	);
	expect(link, "a link in view whose middle is on bare pane").toBeDefined();
	await page.mouse.click(link!.x, link!.y);
	await expect(page.getByTestId("map-links")).toHaveAttribute(
		"data-selected",
		/^l\d+$/,
	);
	await expect(
		page.locator('.react-flow__node[data-faded="true"]').first(),
	).toBeAttached();
	const selected = await page
		.getByTestId("map-links")
		.getAttribute("data-selected");
	// The element panel names the link it was handed, as it loads or fails to.
	await expect(
		page
			.getByRole("complementary")
			.getByText(new RegExp(`\\b${selected}\\b`))
			.first(),
	).toBeVisible();

	const overlay = page.getByRole("button", { name: "Show overlay" });
	await overlay.click();
	await expect(overlay).toHaveAttribute("aria-pressed", "true");

	await page.keyboard.press("Escape");
	await expect(page.getByTestId("map-links")).toHaveAttribute(
		"data-selected",
		"",
	);
	await expect(
		page.locator('.react-flow__node[data-faded="true"]'),
	).toHaveCount(0);
});
