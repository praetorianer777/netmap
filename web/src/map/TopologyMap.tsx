import { useEffect, useState } from 'react';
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
import { fetchGraph } from '../api';
import { ElementNode, layerFill } from './ElementNode';
import { layout, type ElementNode as ElementNodeType } from './layout';

const nodeTypes: NodeTypes = { element: ElementNode };

/**
 * The map of the network: every node and link of the graph, laid out once
 * when it loads. Users pan, zoom and drag nodes; the new positions live only
 * in this view.
 */
export function TopologyMap() {
  const [nodes, setNodes, onNodesChange] = useNodesState<ElementNodeType>([]);
  const [edges, setEdges, onEdgesChange] = useEdgesState<Edge>([]);
  const [status, setStatus] = useState<'loading' | 'ready' | Error>('loading');

  useEffect(() => {
    const ctl = new AbortController();
    fetchGraph(ctl.signal)
      .then(layout)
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
      nodes={nodes}
      edges={edges}
      nodeTypes={nodeTypes}
      onNodesChange={onNodesChange}
      onEdgesChange={onEdgesChange}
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
