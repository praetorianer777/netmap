import { useEffect, useMemo, useState } from 'react';
import {
  Background,
  Controls,
  MiniMap,
  ReactFlow,
  useEdgesState,
  useNodesState,
  type Edge,
  type NodeTypes,
  type OnNodeDrag,
} from '@xyflow/react';
import '@xyflow/react/dist/style.css';
import { fetchGraph, type Graph, type Layer } from '../api';
import { ElementNode, layerFill } from './ElementNode';
import { LAYERS, visibleElements } from './filter';
import { layout, type ElementNode as ElementNodeType } from './layout';
import { fetchPositions, placeStored, savePositions } from './positions';
import { useUnderlayHighlight } from './useUnderlayHighlight';

const nodeTypes: NodeTypes = { element: ElementNode };
const allLayers: ReadonlySet<Layer> = new Set(LAYERS);
const noGraph: Graph = { nodes: [], links: [] };

const keepPositions: OnNodeDrag<ElementNodeType> = (_event, _node, dragged) => {
  savePositions(dragged).catch((err: unknown) => console.error('The new node positions could not be stored:', err));
};

/**
 * The map of the network: every node and link of the graph, laid out once
 * when it loads. Users pan, zoom and drag nodes; a dragged node's position is
 * stored on the server and wins over the layout whenever the map loads again.
 * Nodes and links off the given layers are hidden, not removed, so the others
 * keep their place. Selecting a node or link highlights what it
 * rides over.
 */
export function TopologyMap({ layers = allLayers }: { layers?: ReadonlySet<Layer> }) {
  const [nodes, setNodes, onNodesChange] = useNodesState<ElementNodeType>([]);
  const [edges, setEdges, onEdgesChange] = useEdgesState<Edge>([]);
  const [status, setStatus] = useState<'loading' | 'ready' | Error>('loading');
  const [graph, setGraph] = useState<Graph>();
  const visible = useMemo(() => visibleElements(graph ?? noGraph, layers), [graph, layers]);
  const layeredNodes = useMemo(() => nodes.map((n) => ({ ...n, hidden: !visible.nodes.has(n.id) })), [nodes, visible]);
  const layeredEdges = useMemo(() => edges.map((e) => ({ ...e, hidden: !visible.links.has(e.id) })), [edges, visible]);
  const shown = useUnderlayHighlight(graph, layeredNodes, layeredEdges);

  useEffect(() => {
    const ctl = new AbortController();
    Promise.all([fetchGraph(ctl.signal), fetchPositions(ctl.signal)])
      .then(async ([g, stored]) => {
        setGraph(g);
        const laid = await layout(g);
        return { ...laid, nodes: placeStored(laid.nodes, stored) };
      })
      .then((g) => {
        setNodes(g.nodes);
        setEdges(g.edges);
        setStatus('ready');
      })
      .catch((err: unknown) => {
        if (!ctl.signal.aborted) {
          setStatus(err instanceof Error ? err : new Error(String(err)));
        }
      });
    return () => ctl.abort();
  }, [setNodes, setEdges]);

  if (status === 'loading') {
    return <p className="p-4 text-slate-500">Loading the map…</p>;
  }
  if (status instanceof Error) {
    return (
      <p role="alert" className="p-4 text-red-700">
        The map could not be loaded: {status.message}
      </p>
    );
  }
  return (
    <ReactFlow
      nodes={shown.nodes}
      edges={shown.edges}
      nodeTypes={nodeTypes}
      onNodesChange={onNodesChange}
      onEdgesChange={onEdgesChange}
      onNodeDragStop={keepPositions}
      onNodeClick={shown.select}
      onEdgeClick={shown.select}
      onPaneClick={shown.clear}
      nodesDraggable
      nodesConnectable={false}
      panOnDrag
      zoomOnScroll
      zoomOnPinch
      fitView
      minZoom={0.1}
    >
      <Background />
      <Controls showInteractive={false} />
      <MiniMap pannable zoomable nodeColor={(n) => layerFill[(n as ElementNodeType).data.layer]} />
    </ReactFlow>
  );
}
