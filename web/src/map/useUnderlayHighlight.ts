import { useCallback, useMemo, useState } from 'react';
import type { Edge, Node } from '@xyflow/react';
import { underlay, type RidesOverGraph } from './ridesOver';

const FADED_OPACITY = 0.15;

/**
 * Tracks the selected node or link and fades every node and edge it does not
 * ride over. Pass the returned nodes and edges to React Flow in place of the
 * originals, select on node and edge clicks, and clear on pane clicks.
 */
export function useUnderlayHighlight<N extends Node, E extends Edge>(
  graph: RidesOverGraph | undefined,
  nodes: N[],
  edges: E[],
) {
  const [selected, setSelected] = useState<string>();

  const lit = useMemo(
    () => (graph && selected !== undefined ? underlay(graph, selected) : undefined),
    [graph, selected],
  );

  const shownNodes = useMemo(() => (lit ? nodes.map((n) => fade(n, !lit.has(n.id))) : nodes), [nodes, lit]);
  const shownEdges = useMemo(() => (lit ? edges.map((e) => fade(e, !lit.has(e.id))) : edges), [edges, lit]);

  const select = useCallback((_: unknown, el: { id: string }) => setSelected(el.id), []);
  const clear = useCallback(() => setSelected(undefined), []);

  return { nodes: shownNodes, edges: shownEdges, select, clear };
}

function fade<T extends Node | Edge>(el: T, faded: boolean): T {
  return {
    ...el,
    style: faded ? { ...el.style, opacity: FADED_OPACITY } : el.style,
    domAttributes: { ...el.domAttributes, 'data-faded': String(faded) },
  };
}
