import type { GraphLink, GraphNode } from '../api';

export interface RidesOverGraph {
  nodes: Pick<GraphNode, 'id' | 'ridesOver'>[];
  links: Pick<GraphLink, 'id' | 'ridesOver' | 'a' | 'b'>[];
}

/**
 * Returns the IDs of the element id and of every node and link it rides
 * over, directly or through other elements. The ends of every link in that
 * set are included too, so a highlighted link never points at faded nodes.
 * Cycles and IDs missing from the graph are tolerated; an unknown id yields
 * only itself.
 */
export function underlay(graph: RidesOverGraph, id: string): Set<string> {
  const over = new Map<string, string[]>();
  const ends = new Map<string, [string, string]>();
  for (const n of graph.nodes) over.set(n.id, n.ridesOver);
  for (const l of graph.links) {
    over.set(l.id, l.ridesOver);
    ends.set(l.id, [l.a, l.b]);
  }

  const seen = new Set<string>();
  const stack = [id];
  while (stack.length > 0) {
    const cur = stack.pop()!;
    if (seen.has(cur)) continue;
    seen.add(cur);
    stack.push(...(over.get(cur) ?? []));
  }

  const lit = new Set(seen);
  for (const cur of seen) {
    for (const end of ends.get(cur) ?? []) lit.add(end);
  }
  return lit;
}
