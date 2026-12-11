import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import type { Graph, GraphNode } from '../api';
import { interactive } from '../test/flow';
import { verifies } from '../test/req';
import { TopologyMap } from './TopologyMap';

const at = '2026-12-01T00:00:00Z';

function node(id: string, type: string, layer: GraphNode['layer'], name?: string): GraphNode {
  return {
    id,
    type,
    layer,
    ridesOver: [],
    attrs: name ? [{ name: 'name', state: 'observed', value: name, source: 'test', at }] : [],
  };
}

const graph: Graph = {
  nodes: [node('n1', 'device', 'physical', 'core-1'), node('n2', 'device', 'physical', 'edge-1'), node('n3', 'interface', 'l2')],
  links: [
    { ...node('l1', 'cable', 'physical'), a: 'n1', b: 'n2' },
    { ...node('l2', 'cable', 'physical'), a: 'n1', b: 'n3' },
  ],
};

afterEach(() => {
  vi.unstubAllGlobals();
});

function viewportTransform(container: HTMLElement): string {
  return container.querySelector<HTMLElement>('.react-flow__viewport')!.style.transform;
}

function scale(transform: string): number {
  return Number(transform.match(/scale\(([0-9.]+)\)/)?.[1]);
}

function translate(el: HTMLElement): [number, number] {
  const m = el.style.transform.match(/translate\((-?[0-9.]+)px,\s*(-?[0-9.]+)px\)/);
  return [Number(m?.[1]), Number(m?.[2])];
}

// d3-zoom and d3-drag, which React Flow uses for panning and dragging, read
// event.view. jsdom under Vitest refuses its own window as a MouseEvent view,
// so the view is attached after the event is built.
function drag(el: Element, dx: number, dy: number) {
  const view = el.ownerDocument.defaultView!;
  const send = (type: string, target: Element | Window, x: number, y: number) => {
    const ev = new MouseEvent(type, { bubbles: true, cancelable: true, button: 0, buttons: 1, clientX: x, clientY: y });
    Object.defineProperty(ev, 'view', { value: view });
    fireEvent(target, ev);
  };
  send('mousedown', el, 100, 100);
  send('mousemove', view, 100 + dx / 2, 100 + dy / 2);
  send('mousemove', view, 100 + dx, 100 + dy);
  send('mouseup', view, 100 + dx, 100 + dy);
}

test('map shows nodes and links and lets the user pan, zoom and move nodes', async (ctx) => {
  verifies(ctx, 'NETMAP-R31');
  const fetchMock = vi.fn(async () => new Response(JSON.stringify(graph), { headers: { 'Content-Type': 'application/json' } }));
  vi.stubGlobal('fetch', fetchMock);

  const { container } = render(
    <div style={{ width: 800, height: 600 }}>
      <TopologyMap />
    </div>,
  );

  expect(await screen.findByText('core-1')).toBeInTheDocument();
  expect(fetchMock).toHaveBeenCalledWith('/api/v1/graph', expect.anything());
  expect(screen.getByText('edge-1')).toBeInTheDocument();
  expect(screen.getByText('n3')).toBeInTheDocument();
  expect(screen.getAllByText('device · physical')).toHaveLength(2);
  expect(screen.getByText('interface · l2')).toBeInTheDocument();

  await waitFor(() => expect(container.querySelectorAll('.react-flow__edge')).toHaveLength(2));
  expect(container.querySelector('[data-id="l1"]')).toBeInTheDocument();
  expect(container.querySelector('[data-id="l2"]')).toBeInTheDocument();

  const before = viewportTransform(container);
  fireEvent.click(screen.getByRole('button', { name: /zoom in/i }));
  await waitFor(() => expect(scale(viewportTransform(container))).toBeGreaterThan(scale(before)));

  const zoomed = viewportTransform(container);
  drag(container.querySelector('.react-flow__pane')!, 50, 30);
  await waitFor(() => expect(viewportTransform(container)).not.toBe(zoomed));
  expect(scale(viewportTransform(container))).toBe(scale(zoomed));

  const el = container.querySelector<HTMLElement>('.react-flow__node[data-id="n1"]')!;
  const [x0, y0] = translate(el);
  await interactive(el);
  await act(async () => drag(el, 40, 20));
  await waitFor(() => {
    const [x1, y1] = translate(el);
    expect(x1).toBeGreaterThan(x0);
    expect(y1).toBeGreaterThan(y0);
  });
});
