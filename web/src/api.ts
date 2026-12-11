/** Shapes and calls of the netmap HTTP API under /api/v1 that the web interface uses, as described in internal/api/openapi.json. */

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

/**
 * Calls onExpired whenever a request to the API other than one about the
 * session itself is answered with 401, which after signing in means the
 * session ended: it expired, netmap restarted or the user was removed.
 * It watches every fetch, so that requests made outside this module count
 * too. Returns a function that stops watching.
 */
export function watchExpiredSession(onExpired: () => void): () => void {
  const original = globalThis.fetch;
  const watched: typeof fetch = async (input, init) => {
    const res = await original.call(globalThis, input, init);
    if (res.status === 401 && endsSession(input)) onExpired();
    return res;
  };
  globalThis.fetch = watched;
  return () => {
    if (globalThis.fetch === watched) globalThis.fetch = original;
  };
}

function endsSession(input: RequestInfo | URL): boolean {
  const raw = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url;
  const path = new URL(raw, globalThis.location?.href ?? 'http://localhost/').pathname;
  return path.startsWith('/api/') && path !== '/api/v1/session';
}

export async function signOut(): Promise<void> {
  const res = await fetch('/api/v1/session', { method: 'DELETE' });
  if (!res.ok && res.status !== 401) throw await failure('DELETE', '/api/v1/session', res);
}

export type DiscoveryState = 'running' | 'done' | 'failed' | 'cancelled';

export interface DeviceError {
  address: string;
  error: string;
}

/** A discovery run as GET /api/v1/discoveries/{id} returns it; it never carries credentials. */
export interface Discovery {
  id: string;
  state: DiscoveryState;
  seeds: string[];
  hopLimit: number;
  snmpVersion: '2c' | '3';
  startedAt: string;
  finishedAt?: string;
  devicesVisited: number;
  devicesTotal: number;
  errors: DeviceError[];
  /** ID of the pending import the run staged; present only when it is done. */
  import?: string;
  /** Why the run staged nothing; present only when it failed or was cancelled. */
  reason?: 'cancelled' | 'nothing-found' | 'failed';
  /** Why the run staged nothing, in words; present only when it failed or was cancelled. */
  error?: string;
}

/** Starts an SNMP v2c LLDP discovery from the seeds. */
export function startDiscovery(seeds: string[], community: string, hopLimit?: number): Promise<Discovery> {
  const body: { seeds: string[]; hopLimit?: number; snmp: { version: '2c'; community: string } } = {
    seeds,
    snmp: { version: '2c', community },
  };
  if (hopLimit !== undefined) body.hopLimit = hopLimit;
  return send<Discovery>('POST', '/api/v1/discoveries', body);
}

async function get<T>(path: string, signal?: AbortSignal): Promise<T> {
  const res = await fetch(path, { signal, headers: { Accept: 'application/json' } });
  if (!res.ok) throw await failure('GET', path, res);
  return (await res.json()) as T;
}

export function fetchDiscovery(id: string, signal?: AbortSignal): Promise<Discovery> {
  return get<Discovery>(`/api/v1/discoveries/${encodeURIComponent(id)}`, signal);
}

export function cancelDiscovery(id: string): Promise<Discovery> {
  return send<Discovery>('DELETE', `/api/v1/discoveries/${encodeURIComponent(id)}`, undefined);
}

export type Action = 'add' | 'change' | 'change-source' | 'remove';

/** A value together with the importer, collector or person that supplied it. */
export interface SourcedValue {
  value: string;
  source: string;
}

/** One attribute value an import sets, replaces or takes away. */
export interface ValuePreview {
  action: Action;
  name: string;
  state: State;
  /** What the graph holds now; absent for add. */
  old?: SourcedValue;
  /** What the import sets; absent for remove. */
  new?: SourcedValue;
  /**
   * True for a change of an attribute of another identity key than the
   * element's matchedBy, such as another serial number for a switch
   * recognised by hostname and site.
   */
  contradictsIdentity?: boolean;
}

export interface ElementPreview {
  action: Action;
  /** Graph ID of the element. */
  id: string;
  /** ID of the element in the imported input. */
  from: string;
  type: string;
  layer: Layer;
  /** Graph IDs of a link's ends; absent for nodes. */
  a?: string;
  b?: string;
  /** Attributes of the identity key the element was recognised by; absent for add. */
  matchedBy?: string[];
  values: ValuePreview[];
}

export interface RidesOverPreview {
  action: Action;
  upper: string;
  lower: string;
}

/** What confirming an import would change; elements it leaves unchanged are left out. */
export interface Preview {
  nodes: ElementPreview[];
  links: ElementPreview[];
  ridesOver: RidesOverPreview[];
}

/** A pending import: what confirming it would change in the graph. */
export interface PendingImport {
  id: string;
  importer: string;
  source: string;
  preview: Preview;
  /** True when the source is marked for automatic application and the import was applied at once. */
  applied?: boolean;
}

export function fetchImport(id: string, signal?: AbortSignal): Promise<PendingImport> {
  return get<PendingImport>(`/api/v1/imports/${encodeURIComponent(id)}`, signal);
}

async function act(method: string, path: string): Promise<void> {
  const res = await fetch(path, { method, headers: { Accept: 'application/json' } });
  if (!res.ok) throw await failure(method, path, res);
}

export function confirmImport(id: string): Promise<void> {
  return act('POST', `/api/v1/imports/${encodeURIComponent(id)}/confirm`);
}

export function discardImport(id: string): Promise<void> {
  return act('DELETE', `/api/v1/imports/${encodeURIComponent(id)}`);
}

export type ProblemKind = 'undefined-type' | 'missing-required' | 'undeclared-attribute' | 'layer-mismatch';

/** One way in which an element does not fit its type. */
export interface Problem {
  kind: ProblemKind;
  /** The attribute, for missing-required and undeclared-attribute. */
  attribute?: string;
  /** The type's layer, for layer-mismatch. */
  typeLayer?: Layer;
}

/** A node or link that does not fit its type as the types are defined now. */
export interface Misfit {
  kind: 'node' | 'link';
  id: string;
  type: string;
  layer: Layer;
  problems: Problem[];
}

export async function fetchMisfits(signal?: AbortSignal): Promise<Misfit[]> {
  return (await get<{ misfits: Misfit[] }>('/api/v1/misfits', signal)).misfits;
}

/** A node or link type as GET /api/v1/types lists it; only what the web interface uses. */
export interface TypeInfo {
  name: string;
  kind: 'node' | 'link';
  layer: Layer;
}

export async function fetchTypes(signal?: AbortSignal): Promise<{ nodeTypes: TypeInfo[]; linkTypes: TypeInfo[] }> {
  return get<{ nodeTypes: TypeInfo[]; linkTypes: TypeInfo[] }>('/api/v1/types', signal);
}

/** Gives the node or link another type; returns the element as it is now. */
export function setElementType(kind: 'node' | 'link', id: string, type: string): Promise<GraphNode> {
  return send<GraphNode>('PUT', `/api/v1/${kind}s/${encodeURIComponent(id)}/type`, { type });
}

export type ElementKind = 'node' | 'link';

/** What still depends on an element whose removal netmap refused. */
export interface Dependents {
  /** Links that end at the node. */
  links: string[];
  /** Rides-over relations the element takes part in. */
  ridesOver: { upper: string; lower: string }[];
}

/** A removal refused because other links or relations still depend on the element. */
export class RemovalRefused extends Error {
  constructor(
    message: string,
    readonly dependents: Dependents,
  ) {
    super(message);
    this.name = 'RemovalRefused';
  }
}

function elementPath(kind: ElementKind, id: string): string {
  return `/api/v1/${kind}s/${encodeURIComponent(id)}`;
}

export function fetchElement(kind: ElementKind, id: string, signal?: AbortSignal): Promise<GraphNode | GraphLink> {
  return get<GraphNode | GraphLink>(elementPath(kind, id), signal);
}

async function remove<T>(path: string): Promise<T | undefined> {
  const res = await fetch(path, { method: 'DELETE', headers: { Accept: 'application/json' } });
  if (res.status === 409) {
    const body = (await res.clone().json().catch(() => undefined)) as
      | { error?: string; code?: string; dependents?: Dependents }
      | undefined;
    if (body?.code === 'in_use' && body.dependents !== undefined) {
      throw new RemovalRefused(body.error ?? 'other elements depend on it', body.dependents);
    }
  }
  if (!res.ok) throw await failure('DELETE', path, res);
  return res.status === 204 ? undefined : ((await res.json()) as T);
}

/**
 * Removes the node or link; throws a RemovalRefused naming the links and
 * relations that still depend on it.
 */
export async function removeElement(kind: ElementKind, id: string): Promise<void> {
  await remove<void>(elementPath(kind, id));
}

/** Removes the relation that the element rides over lower; returns the element as it is now. */
export async function removeRidesOver(kind: ElementKind, id: string, lower: string): Promise<GraphNode> {
  return (await remove<GraphNode>(`${elementPath(kind, id)}/rides-over/${encodeURIComponent(lower)}`))!;
}

/** Removes the element's intended or observed value of an attribute; returns the element as it is now. */
export async function removeValue(kind: ElementKind, id: string, state: State, name: string): Promise<GraphNode> {
  return (await remove<GraphNode>(`${elementPath(kind, id)}/attrs/${state}/${encodeURIComponent(name)}`))!;
}
