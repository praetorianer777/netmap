import path from "node:path";
import { expect, mapNode, mapReady, repoRoot, test } from "./netmap";

const r116 = { type: "netmap-requirement", description: "NETMAP-R116" };

test("journey: import a capture, name its host, review and confirm", { annotation: r116 }, async ({
	page,
	netmap,
}) => {
	await page.goto(await netmap.start());
	await mapReady(page);
	await expect(mapNode(page, "host-02")).toHaveCount(0);

	await page.locator("summary", { hasText: "Import" }).click();
	const form = page.getByRole("form", { name: "Import" });
	await form
		.getByLabel("or upload a file")
		.setInputFiles(
			path.join(repoRoot, "testdata/captures/lab1/host-02/ip-addr.json"),
		);
	await form.getByRole("button", { name: "Import" }).click();

	await expect(form.getByRole("alert")).toContainText("does not name its host");
	await form.getByLabel("Host name").fill("host-02");
	await form.getByRole("button", { name: "Import" }).click();

	const preview = page.getByRole("region", { name: "Import preview" });
	await expect(preview).toContainText("Nothing changes until you confirm");
	await expect(
		preview.getByRole("listitem", { name: "Add server server:host-02" }),
	).toBeVisible();
	await expect(
		preview.getByRole("listitem", {
			name: "Add interface interface:host-02/vmbr0",
		}),
	).toBeVisible();
	await expect(mapNode(page, "host-02")).toHaveCount(0);

	await preview.getByRole("button", { name: "Confirm" }).click();
	await expect(preview).toHaveCount(0);
	await mapReady(page);
	await expect(mapNode(page, "host-02")).toBeVisible();
	await expect(mapNode(page, "vmbr0")).toBeVisible();
});
