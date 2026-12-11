import { type RefObject, useEffect, useMemo, useRef, useState } from "react";
import {
	type Edge,
	type Node,
	useOptionsStore,
	useReactFlow,
	useViewportStore,
} from "@xyflow/react";
import type { Layer } from "../api";
import { layerFill } from "./ElementNode";

/**
 * Below this zoom labels are too small to read, and a large graph has too
 * many elements in view for the DOM to keep up while panning, so large
 * graphs are drawn on a canvas instead.
 */
export const OVERVIEW_ZOOM = 0.4;

/** Graphs with more nodes than this are drawn on a canvas when zoomed out. */
export const OVERVIEW_MIN_NODES = 500;

/**
 * The largest picture of the whole map, in pixels, kept for panning. Above
 * it every frame is drawn afresh, which is slower but needs no memory.
 */
const MAX_CACHED_PIXELS = 4096 * 4096;

const EDGE_COLOUR = "#94a3b8";
const MUTED_OPACITY = 0.5;

type MapNode = Node<{ layer: Layer; muted?: boolean }>;

/** Names the node drawn at a point given in client coordinates. */
export type NodeAt = (clientX: number, clientY: number) => string | undefined;

interface Area {
	left: number;
	top: number;
	right: number;
	bottom: number;
}

interface Picture {
	nodes: MapNode[];
	edges: Edge[];
	scale: number;
	canvas: HTMLCanvasElement;
}

/**
 * Draws the nodes and edges as plain shapes on one canvas, following React
 * Flow's viewport: nodes as boxes in their layer's colour, edges as straight
 * lines from the bottom of one node to the top of the other, as the handles
 * sit. Hidden elements are left out; faded and muted ones are drawn faintly.
 * Fits the view to the whole map once it can, then reports whether the
 * current zoom calls for the overview, and puts into
 * `pick` a function that names the node drawn at a point on the screen, so
 * clicks on the pane can still select nodes. The canvas carries data-drawn
 * once it has been drawn.
 */
export function OverviewCanvas({
	nodes,
	edges,
	active,
	onOverview,
	pick,
}: {
	nodes: MapNode[];
	edges: Edge[];
	active: boolean;
	onOverview: (overview: boolean) => void;
	pick: RefObject<NodeAt | undefined>;
}) {
	const canvas = useRef<HTMLCanvasElement>(null);
	const picture = useRef<Picture>(undefined);
	const [x, y, zoom] = useViewportStore((s) => s.transform);
	const width = useViewportStore((s) => s.width);
	const height = useViewportStore((s) => s.height);
	const bounds = useMemo(() => extent(nodes), [nodes]);

	const { fitView } = useReactFlow();
	const ready = useOptionsStore((s) => s.panZoom !== null);
	const [fitted, setFitted] = useState(false);

	// React Flow's fitView prop waits for every node to be measured, which
	// hidden nodes never are, so the overview fits the view itself. Until
	// then the zoom is the default of 1, which must not switch the map to its
	// DOM view for one costly render.
	useEffect(() => {
		if (!ready || width === 0 || height === 0 || fitted) return;
		void fitView({ includeHiddenNodes: true }).then(() => setFitted(true));
	}, [ready, width, height, fitted, fitView]);

	useEffect(() => {
		if (fitted) onOverview(zoom < OVERVIEW_ZOOM);
	}, [fitted, zoom, onOverview]);

	useEffect(() => {
		pick.current = (clientX, clientY) => {
			const box = canvas.current?.getBoundingClientRect();
			if (!box) return undefined;
			const fx = (clientX - box.left - x) / zoom;
			const fy = (clientY - box.top - y) / zoom;
			for (let i = nodes.length - 1; i >= 0; i--) {
				const n = nodes[i]!;
				const { x: nx, y: ny } = n.position;
				if (
					!n.hidden &&
					fx >= nx &&
					fx <= nx + (n.width ?? 0) &&
					fy >= ny &&
					fy <= ny + (n.height ?? 0)
				) {
					return n.id;
				}
			}
			return undefined;
		};
	}, [pick, nodes, x, y, zoom]);

	useEffect(() => {
		const el = canvas.current;
		if (!active || !fitted || !el) return;
		const frame = requestAnimationFrame(() => {
			const ratio = window.devicePixelRatio || 1;
			const w = Math.round(width * ratio);
			const h = Math.round(height * ratio);
			if (el.width !== w || el.height !== h) {
				el.width = w;
				el.height = h;
			}
			const ctx = el.getContext("2d");
			if (!ctx) return;
			ctx.setTransform(1, 0, 0, 1, 0, 0);
			ctx.clearRect(0, 0, w, h);

			const scale = ratio * zoom;
			const pw = Math.ceil((bounds.right - bounds.left) * scale);
			const ph = Math.ceil((bounds.bottom - bounds.top) * scale);
			if (pw * ph <= MAX_CACHED_PIXELS) {
				let p = picture.current;
				if (!p || p.nodes !== nodes || p.edges !== edges || p.scale !== scale) {
					const c = p?.canvas ?? document.createElement("canvas");
					c.width = Math.max(1, pw);
					c.height = Math.max(1, ph);
					const pctx = c.getContext("2d");
					if (!pctx) return;
					pctx.setTransform(
						scale,
						0,
						0,
						scale,
						-bounds.left * scale,
						-bounds.top * scale,
					);
					paint(pctx, nodes, edges, bounds, zoom);
					p = { nodes, edges, scale, canvas: c };
					picture.current = p;
				}
				ctx.drawImage(
					p.canvas,
					Math.round(ratio * x + bounds.left * scale),
					Math.round(ratio * y + bounds.top * scale),
				);
			} else {
				picture.current = undefined;
				ctx.setTransform(scale, 0, 0, scale, ratio * x, ratio * y);
				const left = -x / zoom;
				const top = -y / zoom;
				paint(
					ctx,
					nodes,
					edges,
					{
						left,
						top,
						right: left + width / zoom,
						bottom: top + height / zoom,
					},
					zoom,
				);
			}
			el.dataset.drawn = "true";
		});
		return () => cancelAnimationFrame(frame);
	}, [active, fitted, nodes, edges, bounds, x, y, zoom, width, height]);

	useEffect(() => {
		if (!active) picture.current = undefined;
	}, [active]);

	if (!active) return null;
	return (
		<canvas
			ref={canvas}
			data-testid="map-overview"
			className="pointer-events-none absolute top-0 left-0"
			style={{ width, height, zIndex: 3 }}
		/>
	);
}

function opacity(el: Node | Edge): number {
	const o = el.style?.opacity;
	return typeof o === "number" ? o : 1;
}

function extent(nodes: MapNode[]): Area {
	const area = { left: 0, top: 0, right: 0, bottom: 0 };
	for (const [i, n] of nodes.entries()) {
		const r = n.position.x + (n.width ?? 0);
		const b = n.position.y + (n.height ?? 0);
		if (i === 0 || n.position.x < area.left) area.left = n.position.x;
		if (i === 0 || n.position.y < area.top) area.top = n.position.y;
		if (i === 0 || r > area.right) area.right = r;
		if (i === 0 || b > area.bottom) area.bottom = b;
	}
	return area;
}

function paint(
	ctx: CanvasRenderingContext2D,
	nodes: MapNode[],
	edges: Edge[],
	view: Area,
	zoom: number,
) {
	const byId = new Map(nodes.map((n) => [n.id, n]));
	ctx.lineWidth = 1 / zoom;
	ctx.strokeStyle = EDGE_COLOUR;
	const byOpacity = new Map<number, Path2D>();
	for (const e of edges) {
		if (e.hidden) continue;
		const s = byId.get(e.source);
		const t = byId.get(e.target);
		if (!s || !t || s.hidden || t.hidden) continue;
		const sx = s.position.x + (s.width ?? 0) / 2;
		const sy = s.position.y + (s.height ?? 0);
		const tx = t.position.x + (t.width ?? 0) / 2;
		const ty = t.position.y;
		if (
			Math.max(sx, tx) < view.left ||
			Math.min(sx, tx) > view.right ||
			Math.max(sy, ty) < view.top ||
			Math.min(sy, ty) > view.bottom
		) {
			continue;
		}
		const o = opacity(e);
		let path = byOpacity.get(o);
		if (!path) {
			path = new Path2D();
			byOpacity.set(o, path);
		}
		path.moveTo(sx, sy);
		path.lineTo(tx, ty);
	}
	for (const [o, path] of byOpacity) {
		ctx.globalAlpha = o;
		ctx.stroke(path);
	}

	for (const n of nodes) {
		const w = n.width ?? 0;
		const h = n.height ?? 0;
		const { x, y } = n.position;
		if (
			n.hidden ||
			x + w < view.left ||
			x > view.right ||
			y + h < view.top ||
			y > view.bottom
		) {
			continue;
		}
		ctx.globalAlpha = opacity(n) * (n.data.muted ? MUTED_OPACITY : 1);
		ctx.fillStyle = layerFill[n.data.layer];
		ctx.fillRect(x, y, w, h);
	}
	ctx.globalAlpha = 1;
}
