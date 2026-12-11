import { Handle, Position, type NodeProps } from '@xyflow/react';
import type { Layer } from '../api';
import type { ElementNode as ElementNodeType } from './layout';

export const layerColour: Record<Layer, string> = {
  optical: 'border-fuchsia-500',
  physical: 'border-amber-500',
  l2: 'border-sky-500',
  l3: 'border-emerald-500',
  overlay: 'border-violet-500',
  cloud: 'border-slate-500',
};

export const layerFill: Record<Layer, string> = {
  optical: '#d946ef',
  physical: '#f59e0b',
  l2: '#0ea5e9',
  l3: '#10b981',
  overlay: '#8b5cf6',
  cloud: '#64748b',
};

export function ElementNode({ data }: NodeProps<ElementNodeType>) {
  return (
    <div
      className={`flex h-full w-full flex-col justify-center rounded-md border-2 bg-white px-3 shadow-sm ${layerColour[data.layer]} ${data.muted ? 'border-dashed opacity-50' : ''}`}
    >
      <Handle type="target" position={Position.Top} />
      <div className="truncate text-sm font-medium text-slate-900">{data.label}</div>
      <div className="truncate text-xs text-slate-500">
        {data.detail ?? `${data.type} · ${data.layer}`}
      </div>
      <Handle type="source" position={Position.Bottom} />
    </div>
  );
}
