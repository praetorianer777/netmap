import type { Graph, GraphLink, GraphNode, Layer } from '../src/api';

/**
 * Builds a campus or data centre sized graph that is the same for a given
 * seed: nodes spread over all six layers, each link joining two nodes of its
 * layer, and every node and link above the fibre riding over one element of
 * the layer below, as discovered networks do.
 */
export function generateGraph(nodeCount: number, linkCount: number, seed = 1): Graph {
  const rand = mulberry32(seed);
  const pick = <T>(xs: readonly T[]): T => xs[Math.floor(rand() * xs.length)]!;
  const layers: readonly Layer[] = ['optical', 'physical', 'l2', 'l3', 'overlay', 'cloud'];
  const share = [0.08, 0.3, 0.25, 0.2, 0.1, 0.07];
  const types: Record<Layer, string> = {
    optical: 'fibre-span',
    physical: 'device',
    l2: 'vlan-interface',
    l3: 'ip-interface',
    overlay: 'tunnel-end',
    cloud: 'vpc',
  };

  const at = '2026-12-01T00:00:00Z';
  const nodesBy = new Map<Layer, GraphNode[]>(layers.map((l) => [l, []]));
  const nodes: GraphNode[] = [];
  for (let i = 0; i < nodeCount; i++) {
    let r = rand();
    let li = 0;
    while (li < layers.length - 1 && r >= share[li]!) r -= share[li++]!;
    const layer = layers[li]!;
    const below = li > 0 ? nodesBy.get(layers[li - 1]!)! : [];
    const node: GraphNode = {
      id: `n${i}`,
      type: types[layer],
      layer,
      attrs: [{ name: 'name', state: 'observed', value: `${layer}-${i}`, source: 'generated', at }],
      ridesOver: below.length > 0 ? [pick(below).id] : [],
    };
    nodesBy.get(layer)!.push(node);
    nodes.push(node);
  }

  const linksBy = new Map<Layer, GraphLink[]>(layers.map((l) => [l, []]));
  const links: GraphLink[] = [];
  const populated = layers.filter((l) => nodesBy.get(l)!.length > 1);
  for (let i = 0; i < linkCount; i++) {
    const layer = pick(populated);
    const ends = nodesBy.get(layer)!;
    const a = pick(ends);
    let b = pick(ends);
    while (b === a) b = pick(ends);
    const li = layers.indexOf(layer);
    const below = li > 0 ? linksBy.get(layers[li - 1]!)! : [];
    const link: GraphLink = {
      id: `l${i}`,
      type: `${layer}-link`,
      layer,
      a: a.id,
      b: b.id,
      attrs: [],
      ridesOver: below.length > 0 ? [pick(below).id] : [],
    };
    linksBy.get(layer)!.push(link);
    links.push(link);
  }
  return { nodes, links };
}

function mulberry32(seed: number): () => number {
  let s = seed >>> 0;
  return () => {
    s = (s + 0x6d2b79f5) >>> 0;
    let t = s;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}
