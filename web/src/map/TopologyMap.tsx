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
import { fetchGraph, type Graph, type Layer, type Location } from '../api';
import { collapse, collapsedVisible } from './collapse';
import { ElementNode, layerFill } from './ElementNode';
import { LAYERS, showNode, visibleElements } from './filter';
import { layout, type ElementNode as ElementNodeType } from './layout';
import { useCollapsedSites } from './useCollapsedSites';
import { useUnderlayHighlight } from './useUnderlayHighlight';

const nodeTypes: NodeTypes = { element: ElementNode };
const allLayers: ReadonlySet<Layer> = new Set(LAYERS);
const noGraph: Graph = { nodes: [], links: [] };
const noLocations: readonly Location[] = [];
const noSites: ReadonlySet<string> = new Set();

export interface TopologyMapProps {
  layers?: ReadonlySet<Layer>;
  locations?: readonly Location[];
  collapsedSites?: ReadonlySet<string>;
  onExpandSite?: (siteId: string) => void;
}

/**
 * The map of the network: every node and link of the graph, laid out once
 * when it loads. Users pan, zoom and drag nodes; the new positions live only
 * in this view. Nodes and links off the given layers are hidden, not removed,
 * so the others keep their place; a node off the layers that ends a shown link
 * is drawn muted. Each site in collapsedSites shows as one node;
 * double-clicking it asks onExpandSite to expand it. Selecting a node or link
 * highlights what it rides over.
 */
export function TopologyMap({
  layers = allLayers,
  locations = noLocations,
  collapsedSites = noSites,
  onExpandSite,
}: TopologyMapProps) {
  const [nodes, setNodes, onNodesChange] = useNodesState<ElementNodeType>([]);
  const [edges, setEdges, onEdgesChange] = useEdgesState<Edge>([]);
  const [status, setStatus] = useState<'loading' | 'ready' | Error>('loading');
  const [graph, setGraph] = useState<Graph>();
  const view = useMemo(() => collapse(graph ?? noGraph, locations, collapsedSites), [graph, locations, collapsedSites]);
  const sited = useCollapsedSites(view, edges, setNodes, onExpandSite);
  const visible = useMemo(
    () => collapsedVisible(visibleElements(graph ?? noGraph, layers), view),
    [graph, layers, view],
  );
  const layeredNodes = useMemo(() => nodes.map((n) => showNode(n, visible)), [nodes, visible]);
  const layeredEdges = useMemo(
    () => sited.edges.map((e) => ({ ...e, hidden: !visible.links.has(e.id) })),
    [sited.edges, visible],
  );
  const shown = useUnderlayHighlight(graph && view, layeredNodes, layeredEdges);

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
      onNodeDoubleClick={sited.onNodeDoubleClick}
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
