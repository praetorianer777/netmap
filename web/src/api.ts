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

/** Whether the server requires signing in and, when it does, who is signed in. */
export interface Session {
  name?: string;
  signInRequired: boolean;
}

/** Returns the session, or null when the server requires signing in and there is none. */
export async function fetchSession(signal?: AbortSignal): Promise<Session | null> {
  const res = await fetch('/api/v1/session', { signal, headers: { Accept: 'application/json' } });
  if (res.status === 401) return null;
  if (!res.ok) throw await failure('GET', '/api/v1/session', res);
  return (await res.json()) as Session;
}

/** Signs in; the server keeps the session in an HttpOnly cookie. */
export async function signIn(name: string, password: string): Promise<Session> {
  const res = await fetch('/api/v1/session', {
    method: 'POST',
    headers: { Accept: 'application/json', 'Content-Type': 'application/json' },
    body: JSON.stringify({ name, password }),
  });
  if (!res.ok) {
    let msg = res.status === 401 ? 'Wrong name or password.' : `${res.status} ${res.statusText}`;
    try {
      const body = (await res.json()) as { error?: unknown };
      if (res.status !== 401 && typeof body.error === 'string') msg = body.error;
    } catch {
      // The body is no JSON error; the status line has to do.
    }
    throw new Error(msg);
  }
  return (await res.json()) as Session;
}

export async function signOut(): Promise<void> {
  const res = await fetch('/api/v1/session', { method: 'DELETE' });
  if (!res.ok && res.status !== 401) throw await failure('DELETE', '/api/v1/session', res);
}
