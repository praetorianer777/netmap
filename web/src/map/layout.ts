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

/** The graph's links whose two ends are both nodes of the graph. */
export function drawableLinks(graph: Graph): Graph['links'] {
  const ids = new Set(graph.nodes.map((n) => n.id));
  return graph.links.filter((l) => ids.has(l.a) && ids.has(l.b));
}

/**
 * Above this many nodes ELK's layered algorithm takes seconds to minutes
 * (about 3.5 s for 1,000 nodes, 33 s for 5,000), so larger graphs get the
 * banded layout instead.
 */
export const ELK_MAX_NODES = 500;

/**
 * Places the graph's nodes and turns its links into edges: with ELK's
 * layered algorithm up to ELK_MAX_NODES nodes, in bands per layer above.
 * Links whose ends are not in the graph are left out, because neither ELK
 * nor React Flow can draw an edge to a missing node.
 */
export async function layout(graph: Graph): Promise<{ nodes: ElementNode[]; edges: Edge[] }> {
  const links = drawableLinks(graph);
  const pos = graph.nodes.length > ELK_MAX_NODES ? bands(graph.nodes, links) : await elkLayout(graph.nodes, links);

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

type Positions = Map<string, { x: number; y: number }>;

async function elkLayout(nodes: Graph['nodes'], links: Graph['links']): Promise<Positions> {
  const placed = await (await loadElk()).layout({
    id: 'root',
    layoutOptions: {
      'elk.algorithm': 'layered',
      'elk.direction': 'DOWN',
      'elk.spacing.nodeNode': '40',
      'elk.layered.spacing.nodeNodeBetweenLayers': '60',
    },
    children: nodes.map((n) => ({ id: n.id, width: NODE_WIDTH, height: NODE_HEIGHT })),
    edges: links.map((l) => ({ id: l.id, sources: [l.a], targets: [l.b] })),
  });
  return new Map((placed.children ?? []).map((c) => [c.id, { x: c.x ?? 0, y: c.y ?? 0 }]));
}

const BAND_ORDER: readonly Layer[] = ['cloud', 'overlay', 'l3', 'l2', 'physical', 'optical'];
const COLUMN = NODE_WIDTH + 40;
const ROW = NODE_HEIGHT + 60;

/**
 * Lays the nodes out in linear time: one band of rows per layer, cloud on
 * top and fibre at the bottom, as wide as a screen is wide relative to the
 * whole map. Within a band, nodes follow a breadth-first walk over the
 * band's links, so linked nodes tend to sit near each other.
 */
function bands(nodes: Graph['nodes'], links: Graph['links']): Positions {
  const columns = Math.max(1, Math.ceil(Math.sqrt(((nodes.length * ROW) / COLUMN) * (16 / 9))));
  const layerOf = new Map(nodes.map((n) => [n.id, n.layer]));
  const next = new Map<string, string[]>();
  for (const l of links) {
    if (layerOf.get(l.a) !== l.layer || layerOf.get(l.b) !== l.layer) continue;
    for (const [from, to] of [[l.a, l.b], [l.b, l.a]] as const) {
      const list = next.get(from);
      if (list) list.push(to);
      else next.set(from, [to]);
    }
  }

  const pos: Positions = new Map();
  const queued = new Set<string>();
  let row = 0;
  for (const layer of BAND_ORDER) {
    let i = 0;
    for (const start of nodes) {
      if (start.layer !== layer || queued.has(start.id)) continue;
      const queue = [start.id];
      queued.add(start.id);
      for (let q = 0; q < queue.length; q++) {
        const id = queue[q]!;
        pos.set(id, { x: (i % columns) * COLUMN, y: (row + Math.floor(i / columns)) * ROW });
        i++;
        for (const other of next.get(id) ?? []) {
          if (!queued.has(other)) {
            queued.add(other);
            queue.push(other);
          }
        }
      }
    }
    if (i > 0) row += Math.ceil(i / columns) + 1;
  }
  return pos;
}
