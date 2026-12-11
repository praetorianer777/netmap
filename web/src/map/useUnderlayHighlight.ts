import { useCallback, useMemo, useState } from 'react';
import type { Edge, Node } from '@xyflow/react';
import { overlay, underlay, type RidesOverGraph } from './ridesOver';

const FADED_OPACITY = 0.15;

/** Which way from the selection the highlight follows rides-over. */
export type Direction = 'underlay' | 'overlay';

/**
 * Tracks the selected node or link and fades every node and edge it does not
 * ride over, or, with the direction set to overlay, every node and edge that
 * does not ride over it; nothing fades while the selection is not in graph,
 * such as a node inside a site collapsed after it was selected. Pass the
 * returned nodes and edges to React Flow in place of the originals, select
 * on node and edge clicks, and clear on pane clicks. The direction starts as
 * underlay and stays as set across selections.
 */
export function useUnderlayHighlight<N extends Node, E extends Edge>(
  graph: RidesOverGraph | undefined,
  nodes: N[],
  edges: E[],
) {
  const [selected, setSelected] = useState<string>();
  const [direction, setDirection] = useState<Direction>('underlay');

  const lit = useMemo(() => {
    if (!graph || selected === undefined || !has(graph, selected)) return undefined;
    return direction === 'overlay' ? overlay(graph, selected) : underlay(graph, selected);
  }, [graph, selected, direction]);

  const shownNodes = useMemo(() => (lit ? nodes.map((n) => fade(n, !lit.has(n.id))) : nodes), [nodes, lit]);
  const shownEdges = useMemo(() => (lit ? edges.map((e) => fade(e, !lit.has(e.id))) : edges), [edges, lit]);

  const select = useCallback((_: unknown, el: { id: string }) => setSelected(el.id), []);
  const clear = useCallback(() => setSelected(undefined), []);

  return { nodes: shownNodes, edges: shownEdges, select, clear, selected: lit ? selected : undefined, direction, setDirection };
}

function has(graph: RidesOverGraph, id: string): boolean {
  return graph.nodes.some((n) => n.id === id) || graph.links.some((l) => l.id === id);
}

function fade<T extends Node | Edge>(el: T, faded: boolean): T {
  return {
    ...el,
    style: faded ? { ...el.style, opacity: FADED_OPACITY } : el.style,
    domAttributes: { ...el.domAttributes, 'data-faded': String(faded) },
  };
}
