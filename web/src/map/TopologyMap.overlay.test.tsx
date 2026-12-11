import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import type { Graph, GraphLink, GraphNode } from '../api';
import { verifies } from '../test/req';
import { TopologyMap } from './TopologyMap';

function node(id: string, layer: GraphNode['layer'] = 'physical', ridesOver: string[] = []): GraphNode {
  return { id, type: 'device', layer, ridesOver, attrs: [] };
}

function link(id: string, a: string, b: string, layer: GraphNode['layer'], ridesOver: string[] = []): GraphLink {
  return { ...node(id, layer, ridesOver), type: 'link', a, b };
}

const graph: Graph = {
  nodes: [node('a'), node('b'), node('c'), node('d'), node('e'), node('svc', 'cloud', ['a'])],
  links: [
    link('tunnel', 'a', 'b', 'overlay', ['vlan']),
    link('vlan', 'a', 'b', 'l2', ['cable1', 'cable2']),
    link('cable1', 'a', 'c', 'physical', ['fibre']),
    link('cable2', 'c', 'b', 'physical'),
    link('fibre', 'a', 'c', 'optical'),
    link('other', 'd', 'e', 'physical'),
  ],
};

afterEach(() => {
  vi.unstubAllGlobals();
});

test('highlights every element that rides over the selection, directly or indirectly, and fades the rest', async (ctx) => {
  verifies(ctx, 'NETMAP-R100');
  vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(graph), { headers: { 'Content-Type': 'application/json' } })));

  const { container } = render(
    <div style={{ width: 800, height: 600 }}>
      <TopologyMap />
    </div>,
  );
  await screen.findByText('a');
  await waitFor(() => expect(container.querySelectorAll('.react-flow__edge')).toHaveLength(6));

  const el = (id: string) => container.querySelector<HTMLElement>(`[data-id="${id}"]`)!;
  const faded = () =>
    [...container.querySelectorAll<HTMLElement>('[data-faded="true"]')].map((e) => e.dataset.id).sort();

  expect(screen.queryByRole('button', { name: 'Show overlay' })).toBeNull();

  fireEvent.click(el('fibre'));
  const toggle = await screen.findByRole('button', { name: 'Show overlay' });
  expect(toggle).toHaveAttribute('aria-pressed', 'false');
  await waitFor(() => expect(faded()).toEqual(['b', 'cable1', 'cable2', 'd', 'e', 'other', 'svc', 'tunnel', 'vlan']));

  fireEvent.click(toggle);
  expect(toggle).toHaveAttribute('aria-pressed', 'true');
  await waitFor(() => expect(faded()).toEqual(['cable2', 'd', 'e', 'other', 'svc']));
  for (const id of ['fibre', 'cable1', 'vlan', 'tunnel', 'a', 'b', 'c']) {
    expect(el(id)).toHaveAttribute('data-faded', 'false');
  }
  expect(el('svc')).toHaveStyle({ opacity: '0.15' });

  fireEvent.click(el('a'));
  await waitFor(() => expect(faded()).toEqual(['b', 'c', 'cable1', 'cable2', 'd', 'e', 'fibre', 'other', 'tunnel', 'vlan']));
  expect(el('svc')).toHaveAttribute('data-faded', 'false');

  fireEvent.click(screen.getByRole('button', { name: 'Show overlay' }));
  await waitFor(() => expect(faded()).toEqual(['b', 'c', 'cable1', 'cable2', 'd', 'e', 'fibre', 'other', 'svc', 'tunnel', 'vlan']));

  fireEvent.click(container.querySelector('.react-flow__pane')!);
  await waitFor(() => expect(faded()).toEqual([]));
  expect(screen.queryByRole('button', { name: 'Show overlay' })).toBeNull();
});
