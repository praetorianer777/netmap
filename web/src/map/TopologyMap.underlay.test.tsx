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
  nodes: [node('a'), node('b'), node('c'), node('d'), node('e')],
  links: [
    link('tunnel', 'a', 'b', 'overlay', ['cable1', 'cable2']),
    link('cable1', 'a', 'c', 'physical', ['fibre']),
    link('cable2', 'c', 'b', 'physical'),
    link('fibre', 'a', 'c', 'optical'),
    link('other', 'd', 'e', 'physical'),
  ],
};

afterEach(() => {
  vi.unstubAllGlobals();
});

test('selecting an element highlights what it rides over', async (ctx) => {
  verifies(ctx, 'NETMAP-R33');
  vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(graph), { headers: { 'Content-Type': 'application/json' } })));

  const { container } = render(
    <div style={{ width: 800, height: 600 }}>
      <TopologyMap />
    </div>,
  );
  await screen.findByText('a');
  await waitFor(() => expect(container.querySelectorAll('.react-flow__edge')).toHaveLength(5));

  const el = (id: string) => container.querySelector<HTMLElement>(`[data-id="${id}"]`)!;
  const faded = () =>
    [...container.querySelectorAll<HTMLElement>('[data-faded="true"]')].map((e) => e.dataset.id).sort();

  expect(faded()).toEqual([]);

  fireEvent.click(el('tunnel'));
  await waitFor(() => expect(faded()).toEqual(['d', 'e', 'other']));
  for (const id of ['tunnel', 'cable1', 'cable2', 'fibre', 'a', 'b', 'c']) {
    expect(el(id)).toHaveAttribute('data-faded', 'false');
  }
  expect(el('d')).toHaveStyle({ opacity: '0.15' });

  fireEvent.click(el('cable2'));
  await waitFor(() => expect(faded()).toEqual(['a', 'cable1', 'd', 'e', 'fibre', 'other', 'tunnel']));

  fireEvent.click(el('a'));
  await waitFor(() => expect(faded()).toEqual(['b', 'c', 'cable1', 'cable2', 'd', 'e', 'fibre', 'other', 'tunnel']));

  fireEvent.click(container.querySelector('.react-flow__pane')!);
  await waitFor(() => expect(faded()).toEqual([]));
});
