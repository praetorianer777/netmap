import type {
	Action,
	ElementPreview,
	Preview,
	RidesOverPreview,
	ValuePreview,
} from "../api";

const actionLabels: Record<Action, string> = {
	add: "Add",
	change: "Change",
	"change-source": "Change source",
	remove: "Remove",
};

const actionColours: Record<Action, string> = {
	add: "text-green-800",
	change: "text-amber-800",
	"change-source": "text-amber-800",
	remove: "text-red-800",
};

function ActionLabel({ action }: { action: Action }) {
	return (
		<span className={`font-semibold ${actionColours[action]}`}>
			{actionLabels[action]}
		</span>
	);
}

function describeValue(v: ValuePreview): string {
	const what = `${v.name} (${v.state})`;
	switch (v.action) {
		case "add":
			return `${what}: ${v.new?.value ?? ""} from ${v.new?.source ?? ""}`;
		case "change":
			return `${what}: ${v.old?.value ?? ""} → ${v.new?.value ?? ""} from ${v.new?.source ?? ""}`;
		case "change-source":
			return `${what}: ${v.new?.value ?? ""}, source ${v.old?.source ?? ""} → ${v.new?.source ?? ""}`;
		case "remove":
			return `${what}: ${v.old?.value ?? ""} from ${v.old?.source ?? ""}`;
	}
}

function Contradiction({ el }: { el: ElementPreview }) {
	const by = el.matchedBy?.join(" and ") ?? "its identity";
	return (
		<span role="alert" className="block pl-4 font-sans text-red-800">
			Contradicts the identity: recognised by {by}, but this identifying
			value differs. It may be a replaced device or a wrong record.
		</span>
	);
}

function Element({ el }: { el: ElementPreview }) {
	const name = `${actionLabels[el.action]} ${el.type} ${el.id}`;
	return (
		<li aria-label={name} className="flex flex-col gap-0.5">
			<span>
				<ActionLabel action={el.action} /> {el.type}{" "}
				<span className="font-mono">{el.id}</span>
				{el.a !== undefined && el.b !== undefined && (
					<>
						{" "}
						between <span className="font-mono">{el.a}</span> and{" "}
						<span className="font-mono">{el.b}</span>
					</>
				)}
				{el.from !== el.id && (
					<span className="text-slate-500"> (input: {el.from})</span>
				)}
			</span>
			{el.values.length > 0 && (
				<ul aria-label={`Values of ${el.id}`} className="pl-4">
					{el.values.map((v) => (
						<li key={`${v.name}/${v.state}`} className="font-mono">
							<ActionLabel action={v.action} /> {describeValue(v)}
							{v.contradictsIdentity && <Contradiction el={el} />}
						</li>
					))}
				</ul>
			)}
		</li>
	);
}

function Ride({ r }: { r: RidesOverPreview }) {
	return (
		<li
			aria-label={`${actionLabels[r.action]} ${r.upper} rides over ${r.lower}`}
		>
			<ActionLabel action={r.action} />{" "}
			<span className="font-mono">{r.upper}</span> rides over{" "}
			<span className="font-mono">{r.lower}</span>
		</li>
	);
}

/**
 * Lists every element, value and rides-over relation a pending import would
 * add, change or remove, in the order the API gives them.
 */
export function ImportPreview({ preview }: { preview: Preview }) {
	const { nodes, links, ridesOver } = preview;
	if (nodes.length === 0 && links.length === 0 && ridesOver.length === 0) {
		return <p>This import changes nothing in the map.</p>;
	}
	return (
		<div className="flex max-h-96 flex-col gap-2 overflow-auto">
			{nodes.length > 0 && (
				<>
					<h3 className="font-semibold">Nodes</h3>
					<ul aria-label="Nodes" className="flex flex-col gap-1">
						{nodes.map((el) => (
							<Element key={el.id} el={el} />
						))}
					</ul>
				</>
			)}
			{links.length > 0 && (
				<>
					<h3 className="font-semibold">Links</h3>
					<ul aria-label="Links" className="flex flex-col gap-1">
						{links.map((el) => (
							<Element key={el.id} el={el} />
						))}
					</ul>
				</>
			)}
			{ridesOver.length > 0 && (
				<>
					<h3 className="font-semibold">Rides over</h3>
					<ul aria-label="Rides over" className="flex flex-col gap-1">
						{ridesOver.map((r) => (
							<Ride key={`${r.upper}/${r.lower}`} r={r} />
						))}
					</ul>
				</>
			)}
		</div>
	);
}
