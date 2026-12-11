import { render, screen, waitFor } from '@testing-library/react';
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

afterEach(() => {
  vi.unstubAllGlobals();
});

function serve(graph: Graph) {
  vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(graph), { headers: { 'Content-Type': 'application/json' } })));
}

test('leaves out links to missing nodes and shows how many were left out', async (ctx) => {
  verifies(ctx, 'NETMAP-R97');
  serve({
    nodes: [node('a'), node('b')],
    links: [link('ab', 'a', 'b'), link('ax', 'a', 'gone'), link('yb', 'gone', 'b'), link('xy', 'gone', 'lost')],
  });

  const { container, unmount } = render(
    <div style={{ width: 800, height: 600 }}>
      <TopologyMap />
    </div>,
  );

  await screen.findByText('a');
  await waitFor(() => expect(container.querySelectorAll('.react-flow__edge')).toHaveLength(1));
  expect(container.querySelector('.react-flow__edge[data-id="ab"]')).toBeInTheDocument();
  expect(screen.getByRole('status')).toHaveTextContent('Left out 3 links whose end node is missing.');
  unmount();

  serve({ nodes: [node('a'), node('b')], links: [link('ab', 'a', 'b')] });
  const complete = render(
    <div style={{ width: 800, height: 600 }}>
      <TopologyMap />
    </div>,
  );
  await screen.findByText('a');
  await waitFor(() => expect(complete.container.querySelectorAll('.react-flow__edge')).toHaveLength(1));
  expect(screen.queryByRole('status')).not.toBeInTheDocument();
});
