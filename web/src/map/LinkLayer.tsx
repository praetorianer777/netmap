import { type RefObject, useEffect, useMemo, useState } from "react";
import {
	type Edge,
	type Node,
	useReactFlow,
	useViewportStore,
	ViewportPortal,
} from "@xyflow/react";

const CURVATURE = 0.25;
const LABEL_PAD_X = 4;
const LABEL_PAD_Y = 2;
/** Roughly how wide one character of a 10px label is, to size its background without measuring it. */
const LABEL_CHAR_WIDTH = 5.6;
/** How far from a link, in screen pixels, a click still hits it, as React Flow's interaction width of 20 allows. */
const HIT_PX = 10;
const HIT_STEPS = 24;

/** Names the link drawn at a point given in client coordinates. */
export type LinkAt = (clientX: number, clientY: number) => Edge | undefined;

interface Curve {
	edge: Edge;
	sx: number;
	sy: number;
	c1y: number;
	c2y: number;
	tx: number;
	ty: number;
	left: number;
	top: number;
	right: number;
	bottom: number;
}

/** A rectangle of the map in flow coordinates. */
interface Area {
	left: number;
	top: number;
	right: number;
	bottom: number;
}

/**
 * Draws the links of a large map while it is zoomed in, in place of React
 * Flow's edges: each link as the same curve from the bottom of one node to
 * the top of the other, with its label, and faded and selected links drawn
 * as React Flow would. React Flow mounts every edge as it comes into view
 * and checks every edge against the view on each frame, which on a large map
 * cannot keep up with panning. Here all links near the view share a few SVG
 * paths in the viewport, under the nodes, covering the view and half a view
 * around it; panning only moves them, and they are drawn again when the view
 * leaves that area or the links or nodes change. Hidden links and links to
 * hidden nodes are left out. Puts into `pick` a function that names the link
 * drawn at a point on the screen, so clicks on the pane can still select
 * links.
 */
export function LinkLayer({
	nodes,
	edges,
	pick,
}: {
	nodes: Node[];
	edges: Edge[];
	pick: RefObject<LinkAt | undefined>;
}) {
	const [x, y, zoom] = useViewportStore((s) => s.transform);
	const width = useViewportStore((s) => s.width);
	const height = useViewportStore((s) => s.height);
	const { screenToFlowPosition } = useReactFlow();
	const curves = useMemo(() => toCurves(nodes, edges), [nodes, edges]);
	const [area, setArea] = useState<Area>();

	useEffect(() => {
		if (width === 0 || height === 0) return;
		const w = width / zoom;
		const h = height / zoom;
		const left = -x / zoom;
		const top = -y / zoom;
		if (
			area &&
			left >= area.left &&
			top >= area.top &&
			left + w <= area.right &&
			top + h <= area.bottom
		)
			return;
		setArea({
			left: left - w / 2,
			top: top - h / 2,
			right: left + w * 1.5,
			bottom: top + h * 1.5,
		});
	}, [area, x, y, zoom, width, height]);

	useEffect(() => {
		pick.current = (clientX, clientY) => {
			const { x: fx, y: fy } = screenToFlowPosition({ x: clientX, y: clientY });
			const reach = HIT_PX / zoom;
			let best: Edge | undefined;
			let bestDist = reach;
			for (const c of curves) {
				if (
					fx < c.left - reach ||
					fx > c.right + reach ||
					fy < c.top - reach ||
					fy > c.bottom + reach
				)
					continue;
				const d = distance(c, fx, fy);
				if (d <= bestDist) {
					best = c.edge;
					bestDist = d;
				}
			}
			return best;
		};
		return () => {
			pick.current = undefined;
		};
	}, [pick, curves, zoom, screenToFlowPosition]);

	const drawn = useMemo(
		() => (area ? draw(curves, area) : null),
		[curves, area],
	);
	return <ViewportPortal>{drawn}</ViewportPortal>;
}

function opacity(el: Edge): number {
	const o = el.style?.opacity;
	return typeof o === "number" ? o : 1;
}

function controlOffset(distance: number): number {
	return distance >= 0 ? 0.5 * distance : CURVATURE * 25 * Math.sqrt(-distance);
}

function toCurves(nodes: Node[], edges: Edge[]): Curve[] {
	const byId = new Map<string, Node>();
	for (const n of nodes) byId.set(n.id, n);
	const curves: Curve[] = [];
	for (const e of edges) {
		if (e.hidden) continue;
		const s = byId.get(e.source);
		const t = byId.get(e.target);
		if (!s || !t || s.hidden || t.hidden) continue;
		const sx = s.position.x + (s.width ?? 0) / 2;
		const sy = s.position.y + (s.height ?? 0);
		const tx = t.position.x + (t.width ?? 0) / 2;
		const ty = t.position.y;
		const c1y = sy + controlOffset(ty - sy);
		const c2y = ty - controlOffset(ty - sy);
		curves.push({
			edge: e,
			sx,
			sy,
			c1y,
			c2y,
			tx,
			ty,
			left: Math.min(sx, tx),
			right: Math.max(sx, tx),
			top: Math.min(sy, ty, c2y),
			bottom: Math.max(sy, ty, c1y),
		});
	}
	return curves;
}

function point(c: Curve, t: number): [number, number] {
	const u = 1 - t;
	const a = u * u * u + 3 * u * u * t;
	const b = 3 * u * t * t + t * t * t;
	return [
		a * c.sx + b * c.tx,
		u * u * u * c.sy +
			3 * u * u * t * c.c1y +
			3 * u * t * t * c.c2y +
			t * t * t * c.ty,
	];
}

function distance(c: Curve, px: number, py: number): number {
	let best = Number.POSITIVE_INFINITY;
	let [ax, ay] = point(c, 0);
	for (let i = 1; i <= HIT_STEPS; i++) {
		const [bx, by] = point(c, i / HIT_STEPS);
		const dx = bx - ax;
		const dy = by - ay;
		const len = dx * dx + dy * dy;
		const k =
			len === 0
				? 0
				: Math.max(0, Math.min(1, ((px - ax) * dx + (py - ay) * dy) / len));
		best = Math.min(best, Math.hypot(px - (ax + k * dx), py - (ay + k * dy)));
		ax = bx;
		ay = by;
	}
	return best;
}

function draw(curves: Curve[], area: Area) {
	const paths = new Map<
		string,
		{ opacity: number; selected: boolean; d: string[] }
	>();
	const labels: {
		id: string;
		text: string;
		x: number;
		y: number;
		opacity: number;
	}[] = [];
	const selected: string[] = [];
	for (const c of curves) {
		if (
			c.right < area.left ||
			c.left > area.right ||
			c.bottom < area.top ||
			c.top > area.bottom
		)
			continue;
		const o = opacity(c.edge);
		const sel = c.edge.selected === true;
		if (sel) selected.push(c.edge.id);
		const key = `${o} ${sel}`;
		let group = paths.get(key);
		if (!group) {
			group = { opacity: o, selected: sel, d: [] };
			paths.set(key, group);
		}
		group.d.push(
			`M${c.sx},${c.sy}C${c.sx},${c.c1y} ${c.tx},${c.c2y} ${c.tx},${c.ty}`,
		);
		const lx = (c.sx + c.tx) / 2;
		const ly = c.sy * 0.125 + c.c1y * 0.375 + c.c2y * 0.375 + c.ty * 0.125;
		if (
			typeof c.edge.label === "string" &&
			c.edge.label !== "" &&
			lx >= area.left &&
			lx <= area.right &&
			ly >= area.top &&
			ly <= area.bottom
		) {
			labels.push({
				id: c.edge.id,
				text: c.edge.label,
				x: lx,
				y: ly,
				opacity: o,
			});
		}
	}
	return (
		<svg
			aria-hidden="true"
			data-testid="map-links"
			data-selected={selected.join(" ")}
			className="pointer-events-none absolute overflow-visible"
			style={{
				left: area.left,
				top: area.top,
				width: area.right - area.left,
				height: area.bottom - area.top,
				zIndex: -1,
			}}
			viewBox={`${area.left} ${area.top} ${area.right - area.left} ${area.bottom - area.top}`}
		>
			{[...paths.values()].map((g) => (
				<path
					key={`${g.opacity} ${g.selected}`}
					d={g.d.join("")}
					fill="none"
					stroke={
						g.selected
							? "var(--xy-edge-stroke-selected, var(--xy-edge-stroke-selected-default))"
							: "var(--xy-edge-stroke, var(--xy-edge-stroke-default))"
					}
					strokeWidth={1}
					opacity={g.opacity}
				/>
			))}
			{labels.map((l) => {
				const w = l.text.length * LABEL_CHAR_WIDTH + 2 * LABEL_PAD_X;
				const h = 10 + 2 * LABEL_PAD_Y;
				return (
					<g key={l.id} opacity={l.opacity}>
						<rect
							x={l.x - w / 2}
							y={l.y - h / 2}
							width={w}
							height={h}
							fill="var(--xy-edge-label-background-color, var(--xy-edge-label-background-color-default))"
						/>
						<text
							x={l.x}
							y={l.y}
							fontSize={10}
							textAnchor="middle"
							dominantBaseline="central"
							fill="var(--xy-edge-label-color, var(--xy-edge-label-color-default))"
						>
							{l.text}
						</text>
					</g>
				);
			})}
		</svg>
	);
}
