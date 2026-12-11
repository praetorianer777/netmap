/** Shapes and calls of /api/v1/graph, /api/v1/locations and node placements, as described in internal/api/openapi.json. */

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

/** All levels, outermost first: every level but region belongs in the one before it. */
export const LEVELS: readonly Level[] = ['region', 'site', 'building', 'room', 'rack'];

export interface Location {
  id: string;
  /** What people call the location; absent for locations created before locations had names. */
  name?: string;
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

/** The name of a location, or its ID when it has none. */
export function locationLabel(loc: Location): string {
  return loc.name ?? loc.id;
}

async function failure(method: string, path: string, res: Response): Promise<Error> {
  let msg = `${res.status} ${res.statusText}`;
  try {
    const body = (await res.json()) as { error?: unknown };
    if (typeof body.error === 'string') msg = body.error;
  } catch {
    // The body is no JSON error; the status line has to do.
  }
  return new Error(`${method} ${path}: ${msg}`);
}

async function send<T>(method: string, path: string, body: unknown): Promise<T> {
  const res = await fetch(path, {
    method,
    headers: { Accept: 'application/json', 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  });
  if (!res.ok) throw await failure(method, path, res);
  return (await res.json()) as T;
}

/** Creates a location; the server derives its ID from the name. */
export function createLocation(name: string, level: Level, parent?: string): Promise<Location> {
  return send<Location>('POST', '/api/v1/locations', parent === undefined ? { name, level } : { name, level, parent });
}

/** Places the node in the location, or moves it there; returns the node as it is now. */
export function placeNode(nodeId: string, location: string): Promise<GraphNode> {
  return send<GraphNode>('PUT', `/api/v1/nodes/${encodeURIComponent(nodeId)}/location`, { location });
}

/**
 * Returns the value of an attribute, preferring what was observed in the
 * network over what is intended.
 */
export function attr(el: GraphNode, name: string): string | undefined {
  const values = el.attrs.filter((a) => a.name === name);
  return (values.find((a) => a.state === 'observed') ?? values[0])?.value;
}
