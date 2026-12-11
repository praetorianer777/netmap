import type { Edge, Node } from '@xyflow/react';
import { attr, type Graph, type Layer } from '../api';

export const NODE_WIDTH = 180;
export const NODE_HEIGHT = 56;

export interface ElementData extends Record<string, unknown> {
  label: string;
  type: string;
  layer: Layer;
  /** The site's ID when the node stands for a collapsed site. */
  site?: string;
  /** Replaces the line "type · layer" under the label. */
  detail?: string;
  muted?: boolean;
}

export type ElementNode = Node<ElementData, 'element'>;

// ELK is most of the bundle, so it loads in its own chunk once the first
// graph needs a layout.
let elk: Promise<InstanceType<typeof import('elkjs/lib/elk.bundled.js').default>> | undefined;

function loadElk() {
  elk ??= import('elkjs/lib/elk.bundled.js').then(({ default: ELK }) => new ELK());
  return elk;
}

export function label(node: Graph['nodes'][number]): string {
  return attr(node, 'name') ?? attr(node, 'hostname') ?? node.id;
}

/**
 * Places the graph's nodes with ELK's layered algorithm and turns its links
 * into edges. Links whose ends are not in the graph are left out, because
 * neither ELK nor React Flow can draw an edge to a missing node.
 */
export async function layout(graph: Graph): Promise<{ nodes: ElementNode[]; edges: Edge[] }> {
  const ids = new Set(graph.nodes.map((n) => n.id));
  const links = graph.links.filter((l) => ids.has(l.a) && ids.has(l.b));

  const placed = await (await loadElk()).layout({
    id: 'root',
    layoutOptions: {
      'elk.algorithm': 'layered',
      'elk.direction': 'DOWN',
      'elk.spacing.nodeNode': '40',
      'elk.layered.spacing.nodeNodeBetweenLayers': '60',
    },
    children: graph.nodes.map((n) => ({ id: n.id, width: NODE_WIDTH, height: NODE_HEIGHT })),
    edges: links.map((l) => ({ id: l.id, sources: [l.a], targets: [l.b] })),
  });
  const pos = new Map((placed.children ?? []).map((c) => [c.id, { x: c.x ?? 0, y: c.y ?? 0 }]));

  return {
    nodes: graph.nodes.map((n) => ({
      id: n.id,
      type: 'element',
      position: pos.get(n.id) ?? { x: 0, y: 0 },
      width: NODE_WIDTH,
      height: NODE_HEIGHT,
      data: { label: label(n), type: n.type, layer: n.layer },
    })),
    edges: links.map((l) => ({
      id: l.id,
      source: l.a,
      target: l.b,
      label: attr(l, 'name') ?? l.type,
      data: { layer: l.layer },
    })),
  };
}
