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
} from '@xyflow/react';
import '@xyflow/react/dist/style.css';
import { fetchGraph, type Graph, type Layer } from '../api';
import { ElementNode, layerFill } from './ElementNode';
import { LAYERS, showNode, visibleElements } from './filter';
import { layout, type ElementNode as ElementNodeType } from './layout';
import { useUnderlayHighlight } from './useUnderlayHighlight';

const nodeTypes: NodeTypes = { element: ElementNode };
const allLayers: ReadonlySet<Layer> = new Set(LAYERS);
const noGraph: Graph = { nodes: [], links: [] };

/**
 * The map of the network: every node and link of the graph, laid out once
 * when it loads. Users pan, zoom and drag nodes; the new positions live only
 * in this view. Nodes and links off the given layers are hidden, not removed,
 * so the others keep their place; a node off the layers that ends a shown link
 * is drawn muted. Selecting a node or link highlights what it
 * rides over.
 */
export function TopologyMap({ layers = allLayers }: { layers?: ReadonlySet<Layer> }) {
  const [nodes, setNodes, onNodesChange] = useNodesState<ElementNodeType>([]);
  const [edges, setEdges, onEdgesChange] = useEdgesState<Edge>([]);
  const [status, setStatus] = useState<'loading' | 'ready' | Error>('loading');
  const [graph, setGraph] = useState<Graph>();
  const visible = useMemo(() => visibleElements(graph ?? noGraph, layers), [graph, layers]);
  const layeredNodes = useMemo(() => nodes.map((n) => showNode(n, visible)), [nodes, visible]);
  const layeredEdges = useMemo(() => edges.map((e) => ({ ...e, hidden: !visible.links.has(e.id) })), [edges, visible]);
  const shown = useUnderlayHighlight(graph, layeredNodes, layeredEdges);

  useEffect(() => {
    const ctl = new AbortController();
    fetchGraph(ctl.signal)
      .then((g) => {
        setGraph(g);
        return layout(g);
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
