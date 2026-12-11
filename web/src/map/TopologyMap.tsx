import { useEffect, useMemo, useRef, useState, type MouseEvent } from 'react';
import {
  Background,
  Controls,
  MiniMap,
  Panel,
  ReactFlow,
  useEdgesState,
  useNodesState,
  type Edge,
  type NodeTypes,
  type OnNodeDrag,
} from '@xyflow/react';
import '@xyflow/react/dist/style.css';
import { fetchGraph, type ElementKind, type Graph, type Layer, type Location } from '../api';
import { collapse, collapsedVisible } from './collapse';
import { ElementNode, layerFill } from './ElementNode';
import { LAYERS, showNode, visibleElements } from './filter';
import { drawableLinks, layout, type ElementNode as ElementNodeType } from './layout';
import { LinkLayer, type LinkAt } from './LinkLayer';
import { OVERVIEW_MIN_NODES, OverviewCanvas, type NodeAt } from './OverviewCanvas';
import { deletePositions, fetchPositions, placeStored, savePositions } from './positions';
import { useCollapsedSites } from './useCollapsedSites';
import { useUnderlayHighlight } from './useUnderlayHighlight';

const nodeTypes: NodeTypes = { element: ElementNode };
const allLayers: ReadonlySet<Layer> = new Set(LAYERS);
const noGraph: Graph = { nodes: [], links: [] };
const noLocations: readonly Location[] = [];
const noSites: ReadonlySet<string> = new Set();
const noPlacements: ReadonlyMap<string, string> = new Map();
const panelButton =
  'rounded border border-slate-300 bg-white px-2 py-1 text-sm shadow-sm hover:bg-slate-50 disabled:cursor-not-allowed disabled:opacity-50';

export interface TopologyMapProps {
  layers?: ReadonlySet<Layer>;
  locations?: readonly Location[];
  collapsedSites?: ReadonlySet<string>;
  onExpandSite?: (siteId: string) => void;
  /** Locations of nodes placed since the graph loaded, by node ID; they win over the loaded graph. */
  placements?: ReadonlyMap<string, string>;
  /** Called with the ID of the node the user selects, and with undefined when the selection ends or is no node. */
  onSelectNode?: (nodeId: string | undefined) => void;
  /** Called with the node or link the user selects, and with undefined when the selection ends or is neither. */
  onSelectElement?: (element: SelectedElement | undefined) => void;
}

export interface SelectedElement {
  kind: ElementKind;
  id: string;
}

const keepPositions: OnNodeDrag<ElementNodeType> = (_event, _node, dragged) => {
  savePositions(dragged.filter((n) => n.data.site === undefined)).catch((err: unknown) => console.error('The new node positions could not be stored:', err));
};

/**
 * The map of the network: every node and link of the graph, laid out once
 * when it loads. Users pan, zoom and drag nodes; a dragged node's position is
 * stored on the server and wins over the layout whenever the map loads again.
 * Nodes and links off the given layers are hidden, not removed, so the others
 * keep their place; a node off the layers that ends a shown link is drawn
 * muted. Each site in collapsedSites shows as one node, placed where its
 * members stand and never stored; double-clicking it asks onExpandSite to
 * expand it. Nodes in placements count as placed there when sites collapse.
 * Escape ends the selection, as a click on the empty map does.
 * Selecting a node or link highlights what it rides over and tells
 * onSelectNode which node, if any, is selected; a button then switches the
 * highlight to what rides over the selection, its overlay, and back. Links
 * with an end that is not in the graph are left out, and the map says how
 * many. A
 * large graph zoomed out is drawn on a canvas, where nodes keep their place
 * but are neither labelled nor draggable; zoomed in, its links are drawn as
 * one layer under the nodes and selected by clicking the pane.
 * Resetting the layout deletes the stored positions of all nodes, or of the
 * selected ones, and places those nodes where the automatic layout puts them.
 */
export function TopologyMap({
  layers = allLayers,
  locations = noLocations,
  collapsedSites = noSites,
  onExpandSite,
  placements = noPlacements,
  onSelectNode,
  onSelectElement,
}: TopologyMapProps) {
  const [nodes, setNodes, onNodesChange] = useNodesState<ElementNodeType>([]);
  const [edges, setEdges, onEdgesChange] = useEdgesState<Edge>([]);
  const [status, setStatus] = useState<'loading' | 'ready' | Error>('loading');
  const [graph, setGraph] = useState<Graph>();
  const leftOut = useMemo(() => (graph ? graph.links.length - drawableLinks(graph).length : 0), [graph]);
  const placed = useMemo(() => withPlacements(graph, placements), [graph, placements]);
  const view = useMemo(() => collapse(placed ?? noGraph, locations, collapsedSites), [placed, locations, collapsedSites]);
  const sited = useCollapsedSites(view, nodes, edges, setNodes, onExpandSite);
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
  const large = nodes.length > OVERVIEW_MIN_NODES;
  const [zoomedOut, setZoomedOut] = useState(true);
  const overview = large && zoomedOut;
  // In the overview React Flow keeps the nodes, hidden, to fit the view to
  // them, but no edges: it would track hidden edges in view on every frame.
  // Zoomed in, a large map's links are drawn by LinkLayer for the same reason.
  const drawn = useMemo(
    () =>
      overview
        ? { nodes: shown.nodes.map((n) => ({ ...n, hidden: true })), edges: [] }
        : large
          ? { nodes: shown.nodes, edges: [] }
          : shown,
    [overview, large, shown],
  );
  const pick = useRef<NodeAt>(undefined);
  const pickLink = useRef<LinkAt>(undefined);
  const selectLink = (id: string | undefined) => {
    if (large) setEdges((es) => es.map((e) => (e.id === id ? { ...e, selected: true } : e.selected ? { ...e, selected: false } : e)));
  };
  const [resetError, setResetError] = useState<Error>();
  const selectedNodes = nodes.filter((n) => n.selected && n.data.site === undefined).map((n) => n.id);
  const resetLayout = async (ids?: string[]) => {
    if (graph === undefined) return;
    try {
      setResetError(undefined);
      await deletePositions(ids);
      const laid = await layout(graph);
      const fresh = new Map(laid.nodes.map((n) => [n.id, n.position]));
      const reset = ids === undefined ? undefined : new Set(ids);
      setNodes((prev) =>
        prev.map((n) => {
          const at = fresh.get(n.id);
          return at !== undefined && (reset === undefined || reset.has(n.id)) ? { ...n, position: at } : n;
        }),
      );
    } catch (err: unknown) {
      setResetError(err instanceof Error ? err : new Error(String(err)));
    }
  };
  const isNode = (id: string | undefined) => (id !== undefined && graph?.nodes.some((n) => n.id === id) ? id : undefined);
  const select = (id: string | undefined) => {
    const node = isNode(id);
    onSelectNode?.(node);
    if (node !== undefined) onSelectElement?.({ kind: 'node', id: node });
    else if (id !== undefined && graph?.links.some((l) => l.id === id)) onSelectElement?.({ kind: 'link', id });
    else onSelectElement?.(undefined);
  };
  const paneClick = (event: MouseEvent) => {
    const link = overview ? undefined : pickLink.current?.(event.clientX, event.clientY);
    if (link) {
      edgeClick(event, link);
      selectLink(link.id);
      return;
    }
    selectLink(undefined);
    const id = overview ? pick.current?.(event.clientX, event.clientY) : undefined;
    if (id === undefined) shown.clear();
    else shown.select(event, { id });
    select(id);
  };
  const nodeClick = (event: MouseEvent, n: ElementNodeType) => {
    selectLink(undefined);
    shown.select(event, n);
    select(n.id);
  };
  const edgeClick = (event: MouseEvent, e: Edge) => {
    shown.select(event, e);
    select(e.id);
  };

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

  const { clear } = shown;
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== 'Escape' || event.defaultPrevented) return;
      clear();
      setNodes((ns) => (ns.some((n) => n.selected) ? ns.map((n) => ({ ...n, selected: false })) : ns));
      setEdges((es) => (es.some((e) => e.selected) ? es.map((e) => ({ ...e, selected: false })) : es));
      onSelectNode?.(undefined);
      onSelectElement?.(undefined);
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [clear, setNodes, setEdges, onSelectNode, onSelectElement]);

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
      nodes={drawn.nodes}
      edges={drawn.edges}
      nodeTypes={nodeTypes}
      onNodesChange={onNodesChange}
      onEdgesChange={onEdgesChange}
      onNodeDragStop={keepPositions}
      onNodeClick={nodeClick}
      onNodeDoubleClick={sited.onNodeDoubleClick}
      onEdgeClick={edgeClick}
      onPaneClick={paneClick}
      nodesDraggable
      nodesConnectable={false}
      panOnDrag
      zoomOnScroll
      zoomOnPinch
      fitView={!large}
      onlyRenderVisibleElements={large}
      minZoom={large ? 0.02 : 0.1}
    >
      <Background />
      <Panel position="top-left" className="flex flex-col items-start gap-1">
        <div className="flex gap-1">
          <button type="button" className={panelButton} onClick={() => void resetLayout()}>
            Reset layout
          </button>
          <button
            type="button"
            className={panelButton}
            disabled={selectedNodes.length === 0}
            onClick={() => void resetLayout(selectedNodes)}
          >
            Reset selected
          </button>
        </div>
        {resetError && (
          <p role="alert" className="rounded bg-white px-2 py-1 text-sm text-red-700 shadow-sm">
            The layout could not be reset: {resetError.message}
          </p>
        )}
      </Panel>
      <Controls showInteractive={false} fitViewOptions={large ? { includeHiddenNodes: true } : undefined} />
      {!overview && <MiniMap pannable zoomable nodeColor={(n) => layerFill[(n as ElementNodeType).data.layer]} />}
      {shown.selected !== undefined && (
        <Panel position="top-right">
          <button
            type="button"
            aria-pressed={shown.direction === 'overlay'}
            className="rounded border border-slate-300 bg-white px-2 py-1 text-sm shadow-sm hover:bg-slate-50 aria-pressed:bg-sky-100"
            onClick={() => shown.setDirection(shown.direction === 'overlay' ? 'underlay' : 'overlay')}
          >
            Show overlay
          </button>
        </Panel>
      )}
      {large && !overview && <LinkLayer nodes={shown.nodes} edges={shown.edges} pick={pickLink} />}
      {large && (
        <OverviewCanvas nodes={shown.nodes} edges={shown.edges} active={overview} onOverview={setZoomedOut} pick={pick} />
      )}
      {leftOut > 0 && (
        <Panel position="top-center" role="status" className="rounded bg-amber-50 px-3 py-1 text-sm text-amber-800 shadow">
          Left out {leftOut === 1 ? '1 link' : `${leftOut} links`} whose end node is missing.
        </Panel>
      )}
    </ReactFlow>
  );
}

function withPlacements(graph: Graph | undefined, placements: ReadonlyMap<string, string>): Graph | undefined {
  if (graph === undefined || placements.size === 0) return graph;
  return {
    ...graph,
    nodes: graph.nodes.map((n) => {
      const location = placements.get(n.id);
      return location === undefined || location === n.location ? n : { ...n, location };
    }),
  };
}
