import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import type { Graph, GraphLink, GraphNode } from '../api';
import { verifies } from '../test/req';
import { TopologyMap } from './TopologyMap';

function node(id: string): GraphNode {
  return { id, type: 'device', layer: 'physical', ridesOver: [], attrs: [] };
}

function link(id: string, a: string, b: string): GraphLink {
  return { ...node(id), type: 'cable', a, b };
}

const graph: Graph = {
  nodes: [node('a'), node('b'), node('c'), node('d')],
  links: [link('ab', 'a', 'b'), link('cd', 'c', 'd')],
};

afterEach(() => {
  vi.unstubAllGlobals();
});

test('pressing Escape clears the selection and unfades all elements', async (ctx) => {
  verifies(ctx, 'NETMAP-R99');
  vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(graph), { headers: { 'Content-Type': 'application/json' } })));
  const onSelectNode = vi.fn();

  const { container } = render(
    <div style={{ width: 800, height: 600 }}>
      <TopologyMap onSelectNode={onSelectNode} />
    </div>,
  );
  await screen.findByText('a');
  await waitFor(() => expect(container.querySelectorAll('.react-flow__edge')).toHaveLength(2));

  const faded = () =>
    [...container.querySelectorAll<HTMLElement>('[data-faded="true"]')].map((e) => e.dataset.id).sort();
  const selected = () => [...container.querySelectorAll<HTMLElement>('.selected[data-id]')].map((e) => e.dataset.id);

  fireEvent.click(container.querySelector('[data-id="a"]')!);
  await waitFor(() => expect(faded()).toEqual(['ab', 'b', 'c', 'cd', 'd']));
  expect(selected()).toEqual(['a']);
  expect(onSelectNode).toHaveBeenLastCalledWith('a');

  fireEvent.keyDown(document.body, { key: 'Escape' });
  await waitFor(() => expect(faded()).toEqual([]));
  expect(selected()).toEqual([]);
  expect(onSelectNode).toHaveBeenLastCalledWith(undefined);
  for (const id of ['a', 'b', 'c', 'd', 'ab', 'cd']) {
    expect(container.querySelector(`[data-id="${id}"]`)).not.toHaveStyle({ opacity: '0.15' });
  }
});
