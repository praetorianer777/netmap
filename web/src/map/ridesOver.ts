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
  for (const el of [...graph.nodes, ...graph.links]) over.set(el.id, el.ridesOver);
  return reach(graph, id, over);
}

/**
 * Returns the IDs of the element id and of every node and link that rides
 * over it, directly or through other elements: the reverse of underlay, with
 * the same treatment of link ends, cycles and unknown IDs.
 */
export function overlay(graph: RidesOverGraph, id: string): Set<string> {
  const carries = new Map<string, string[]>();
  for (const el of [...graph.nodes, ...graph.links]) {
    for (const under of el.ridesOver) {
      const riders = carries.get(under);
      if (riders) riders.push(el.id);
      else carries.set(under, [el.id]);
    }
  }
  return reach(graph, id, carries);
}

function reach(graph: RidesOverGraph, id: string, next: Map<string, string[]>): Set<string> {
  const seen = new Set<string>();
  const stack = [id];
  while (stack.length > 0) {
    const cur = stack.pop()!;
    if (seen.has(cur)) continue;
    seen.add(cur);
    stack.push(...(next.get(cur) ?? []));
  }

  const ends = new Map(graph.links.map((l) => [l.id, [l.a, l.b]]));
  const lit = new Set(seen);
  for (const cur of seen) {
    for (const end of ends.get(cur) ?? []) lit.add(end);
  }
  return lit;
}
