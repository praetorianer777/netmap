/** Shapes of GET /api/v1/graph and /api/v1/locations, as described in internal/api/openapi.json. */

export type Layer = 'optical' | 'physical' | 'l2' | 'l3' | 'overlay' | 'cloud';

export type State = 'intended' | 'observed';

export interface AttrValue {
  name: string;
  state: State;
  value: string;
  source: string;
  at: string;
}

export interface GraphNode {
  id: string;
  type: string;
  layer: Layer;
  attrs: AttrValue[];
  ridesOver: string[];
  /** ID of the location the node is placed in; absent when it is placed nowhere. */
  location?: string;
}

export interface GraphLink extends GraphNode {
  a: string;
  b: string;
}

export interface Graph {
  nodes: GraphNode[];
  links: GraphLink[];
}

export async function fetchGraph(signal?: AbortSignal): Promise<Graph> {
  const res = await fetch('/api/v1/graph', { signal, headers: { Accept: 'application/json' } });
  if (!res.ok) {
    throw new Error(`GET /api/v1/graph: ${res.status} ${res.statusText}`);
  }
  return (await res.json()) as Graph;
}

export type Level = 'region' | 'site' | 'building' | 'room' | 'rack';

export interface Location {
  id: string;
  level: Level;
  /** ID of the location one level above; absent for a region. */
  parent?: string;
}

export async function fetchLocations(signal?: AbortSignal): Promise<Location[]> {
  const res = await fetch('/api/v1/locations', { signal, headers: { Accept: 'application/json' } });
  if (!res.ok) {
    throw new Error(`GET /api/v1/locations: ${res.status} ${res.statusText}`);
  }
  return ((await res.json()) as { locations: Location[] }).locations;
}

/**
 * Returns the value of an attribute, preferring what was observed in the
 * network over what is intended.
 */
export function attr(el: GraphNode, name: string): string | undefined {
  const values = el.attrs.filter((a) => a.name === name);
  return (values.find((a) => a.state === 'observed') ?? values[0])?.value;
}
