import { expect, test, type Page } from '@playwright/test';
import { generateGraph } from './graph';

const NODES = 5000;
const LINKS = 10000;
const MAX_DRAW_MS = 3000;
const MIN_FPS = 30;
const PAN_MS = 2000;

declare global {
  interface Window {
    netmapDrawnAt?: number;
    netmapFrames?: { start: () => void; stop: () => { frames: number; ms: number; worstMs: number } };
  }
}

// Installed before the app loads: notes the first frame painted with the map
// in it, either as the overview canvas or as React Flow nodes and edges, and
// counts animation frames on request. requestAnimationFrame
// runs once per frame the browser manages to draw, so a busy main thread
// shows as fewer frames.
function probe() {
  const watch = () => {
    const drawn =
      document.querySelector('[data-drawn]') ??
      (document.querySelector('.react-flow__node') && document.querySelector('.react-flow__edge'));
    if (drawn) {
      requestAnimationFrame(() => {
        window.netmapDrawnAt = performance.now();
      });
      return;
    }
    requestAnimationFrame(watch);
  };
  requestAnimationFrame(watch);

  let running = false;
  let frames = 0;
  let first = 0;
  let last = 0;
  let worst = 0;
  const tick = (t: number) => {
    if (!running) return;
    if (frames > 0) worst = Math.max(worst, t - last);
    else first = t;
    last = t;
    frames++;
    requestAnimationFrame(tick);
  };
  window.netmapFrames = {
    start() {
      running = true;
      frames = 0;
      worst = 0;
      requestAnimationFrame(tick);
    },
    stop() {
      running = false;
      return { frames: frames - 1, ms: last - first, worstMs: worst };
    },
  };
}

async function emptyPanePoint(page: Page): Promise<{ x: number; y: number }> {
  const point = await page.evaluate(() => {
    const pane = document.querySelector('.react-flow__pane')!.getBoundingClientRect();
    for (let y = pane.top + pane.height * 0.3; y < pane.bottom - pane.height * 0.3; y += 3) {
      for (let x = pane.left + pane.width * 0.3; x < pane.right - pane.width * 0.3; x += 3) {
        if (document.elementFromPoint(x, y)?.classList.contains('react-flow__pane')) return { x, y };
      }
    }
    return undefined;
  });
  expect(point, 'a spot of empty pane to drag').toBeDefined();
  return point!;
}

interface Pan {
  fps: number;
  worstMs: number;
  moves: number;
  ms: number;
}

async function pan(page: Page, from: { x: number; y: number }, reach: number): Promise<Pan> {
  await page.mouse.move(from.x, from.y);
  await page.mouse.down();
  await page.evaluate(() => window.netmapFrames!.start());
  const began = Date.now();
  let moves = 0;
  while (Date.now() - began < PAN_MS) {
    await page.mouse.move(from.x + reach * Math.sin(moves / 20), from.y + (reach / 2) * Math.sin(moves / 31));
    moves++;
  }
  const frames = await page.evaluate(() => window.netmapFrames!.stop());
  await page.mouse.up();
  return { fps: (frames.frames * 1000) / frames.ms, worstMs: frames.worstMs, moves, ms: frames.ms };
}

function record(name: string, p: Pan) {
  test.info().annotations.push(
    { type: `${name}-fps`, description: p.fps.toFixed(1) },
    { type: `${name}-worst-frame-ms`, description: p.worstMs.toFixed(1) },
  );
  console.log(
    `map-size: ${name} ${p.ms.toFixed(0)} ms with ${p.moves} pointer moves, ${p.fps.toFixed(1)} frames per second, worst frame ${p.worstMs.toFixed(1)} ms`,
  );
}

async function zoomTo(page: Page, zoom: number) {
  const pane = (await page.locator('.react-flow__pane').boundingBox())!;
  await page.mouse.move(pane.x + pane.width / 2, pane.y + pane.height / 2);
  const scale = () =>
    page.evaluate(() => new DOMMatrixReadOnly(getComputedStyle(document.querySelector('.react-flow__viewport')!).transform).a);
  for (let i = 0; i < 50 && (await scale()) < zoom; i++) {
    await page.mouse.wheel(0, -100);
    await page.waitForTimeout(50);
  }
  await expect(page.locator('.react-flow__node').first()).toBeVisible();
}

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
