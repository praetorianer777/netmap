import { expect, test } from '@playwright/test';
import { emptyPanePoint, pan, probe, record, zoomTo } from './frames';
import { generateGraph } from './graph';

const NODES = 5000;
const LINKS = 10000;
const MAX_DRAW_MS = 3000;
const MIN_FPS = 30;

test('map-size', async ({ page }) => {
  test.info().annotations.push({ type: 'netmap-requirement', description: 'NETMAP-R37' });
  const body = JSON.stringify(generateGraph(NODES, LINKS));
  await page.route('**/api/v1/graph', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body }),
  );
  await page.route('**/api/v1/locations', (route) => route.fulfill({ json: { locations: [] } }));
  await page.route('**/api/v1/positions', (route) =>
    route.request().method() === 'GET' ? route.fulfill({ json: { positions: {} } }) : route.fulfill({ status: 204 }),
  );
  await page.addInitScript(probe);

  await page.goto('/');
  await page.waitForFunction(() => window.netmapDrawnAt !== undefined, undefined, { timeout: 60_000 });
  const drawnMs = await page.evaluate(() => window.netmapDrawnAt!);
  test.info().annotations.push({ type: 'drawn-ms', description: drawnMs.toFixed(0) });
  console.log(`map-size: ${NODES} nodes and ${LINKS} links drawn ${drawnMs.toFixed(0)} ms after navigation`);

  const overview = await pan(page, await emptyPanePoint(page), 150);
  record('pan', overview);
  expect.soft(drawnMs, 'milliseconds from navigation until the map is drawn').toBeLessThanOrEqual(MAX_DRAW_MS);
  expect.soft(overview.fps, 'frames per second while panning').toBeGreaterThanOrEqual(MIN_FPS);

  // Not part of the requirement's limits, which the story measures on the
  // first view; recorded to show how the zoomed-in DOM view keeps up. Its
  // edges cover the pane, so the drag goes through the minimap.
  await zoomTo(page, 0.5);
  const minimap = page.locator('.react-flow__minimap');
  await expect(minimap).toBeVisible();
  const box = (await minimap.boundingBox())!;
  record('pan-zoomed-in', await pan(page, { x: box.x + box.width / 2, y: box.y + box.height / 2 }, 15));

});
