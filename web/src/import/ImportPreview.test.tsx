import { render, screen, within } from "@testing-library/react";
import { expect, test } from "vitest";
import type { Preview } from "../api";
import { verifies } from "../test/req";
import { ImportPreview } from "./ImportPreview";

const otherSerial: Preview = {
	nodes: [
		{
			action: "change",
			id: "sw1",
			from: "x",
			type: "switch",
			layer: "physical",
			matchedBy: ["hostname", "site"],
			values: [
				{
					action: "change",
					name: "os-version",
					state: "observed",
					old: { value: "9.2", source: "collector:snmp" },
					new: { value: "9.3", source: "collector:snmp" },
				},
				{
					action: "change",
					name: "serial",
					state: "observed",
					old: { value: "S1", source: "collector:snmp" },
					new: { value: "S9", source: "collector:snmp" },
					contradictsIdentity: true,
				},
			],
		},
	],
	links: [],
	ridesOver: [],
};

test("a value contradicting the identity is flagged", (ctx) => {
	verifies(ctx, "NETMAP-R88");
	render(<ImportPreview preview={otherSerial} />);
	const values = within(screen.getByRole("list", { name: "Values of sw1" }));
	const alert = values.getByRole("alert");
	expect(alert.closest("li")).toHaveTextContent("serial (observed): S1 → S9");
	expect(alert).toHaveTextContent("recognised by hostname and site");
	expect(values.getAllByRole("alert")).toHaveLength(1);
});
