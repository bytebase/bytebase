import type { ReactElement } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, describe, expect, test, vi } from "vitest";
import {
  MCP_CAPABILITY_ROWS,
  servedRows,
} from "@/components/mcp/mcpCapabilityRows";
import type { MCPServingMode } from "@/components/mcp/mcpPolicy";
import {
  MCPSetting_Capability,
  MCPSetting_Customized_Row,
} from "@/types/proto-es/v1/setting_service_pb";
import { MCPCapabilityLadder } from "./MCPCapabilityLadder";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

vi.mock("react-i18next", () => ({
  useTranslation: () => ({
    t: (key: string, vars?: Record<string, string>) =>
      vars ? `${key}(${Object.values(vars).join(",")})` : key,
  }),
}));

const renderIntoContainer = (element: ReactElement) => {
  const container = document.createElement("div");
  document.body.appendChild(container);
  const root = createRoot(container);
  act(() => {
    root.render(element);
  });
  return {
    container,
    rerender: (next: ReactElement) => act(() => root.render(next)),
    unmount: () =>
      act(() => {
        root.unmount();
        container.remove();
      }),
  };
};

const ladder = ({
  mode = MCPSetting_Capability.READ_ONLY as MCPServingMode,
  ...props
}: Partial<Parameters<typeof MCPCapabilityLadder>[0]>) => (
  <MCPCapabilityLadder
    mode={mode}
    allowed={servedRows(mode)}
    expanded={true}
    onExpandedChange={() => undefined}
    {...props}
  />
);

const rowItems = (container: HTMLElement) => [
  ...container.querySelectorAll("li"),
];

const servedIds = (container: HTMLElement) =>
  rowItems(container)
    .filter((item) => item.textContent?.includes("settings.mcp.ladder.tier."))
    .map(
      (item) =>
        MCP_CAPABILITY_ROWS.find((row) =>
          item.textContent?.includes(`row.${row.id}.title`)
        )?.id
    );

describe("MCPCapabilityLadder", () => {
  afterEach(() => {
    document.body.innerHTML = "";
  });

  test("rows sit in three groups that keep their place in every mode, then the floor", () => {
    const groupItems = (container: HTMLElement) =>
      [...container.querySelectorAll("ul")].map((list) =>
        [...list.querySelectorAll("li")].map((item) => {
          const text = item.textContent ?? "";
          if (text.includes("settings.mcp.ladder.floor.text")) return "floor";
          return MCP_CAPABILITY_ROWS.find((row) =>
            text.includes(`row.${row.id}.title`)
          )?.id;
        })
      );
    const inGroups = [
      [
        "read-schemas",
        "run-queries",
        "run-statements",
        "export",
        "saved-queries",
      ],
      [
        "read-changes",
        "propose",
        "roll-out",
        "approve",
        "request-access",
        "data-access",
      ],
      [
        "read-workspace",
        "read-audit-log",
        "read-policies",
        "instances",
        "databases",
        "projects",
        "accounts",
        "workspace-settings",
        "connected-services",
        "users",
        "custom-roles",
        "sign-in",
        "change-policies",
        "data-policies",
      ],
      ["floor"],
    ];
    for (const mode of [
      MCPSetting_Capability.READ_ONLY,
      MCPSetting_Capability.READ_WRITE,
    ] as const) {
      const { container, unmount } = renderIntoContainer(ladder({ mode }));
      expect(groupItems(container)).toEqual(inGroups);
      unmount();
    }
  });

  test("the tier tag rides the served rows only", () => {
    const readOnly = renderIntoContainer(
      ladder({ mode: MCPSetting_Capability.READ_ONLY })
    );
    expect(servedIds(readOnly.container)).toEqual([
      "read-schemas",
      "run-queries",
      "read-changes",
      "read-workspace",
      "read-audit-log",
      "read-policies",
    ]);
    // No "write" badge may appear under a mode that serves no write row.
    expect(readOnly.container.textContent).not.toContain(
      "settings.mcp.ladder.tier.write"
    );
    expect(readOnly.container.textContent).toContain(
      "settings.mcp.ladder.tier.read"
    );
    readOnly.unmount();

    const readWrite = renderIntoContainer(
      ladder({ mode: MCPSetting_Capability.READ_WRITE })
    );
    expect(servedIds(readWrite.container)).toHaveLength(25);
    expect(readWrite.container.textContent).toContain(
      "settings.mcp.ladder.tier.write"
    );
    readWrite.unmount();
  });

  test("a Customized policy lists its own rows and says how many", () => {
    const allowed = servedRows(MCPSetting_Capability.CUSTOMIZED, [
      MCPSetting_Customized_Row.READ_WORKSPACE,
      MCPSetting_Customized_Row.PROPOSE_CHANGES,
    ]);
    const open = renderIntoContainer(
      ladder({ mode: MCPSetting_Capability.CUSTOMIZED, allowed })
    );
    expect(servedIds(open.container)).toEqual(["propose", "read-workspace"]);
    open.unmount();

    const closed = renderIntoContainer(
      ladder({
        mode: MCPSetting_Capability.CUSTOMIZED,
        allowed,
        expanded: false,
      })
    );
    expect(closed.container.textContent).toContain(
      "settings.mcp.ladder.summary.customized(2,25)"
    );
    closed.unmount();
  });

  test("a capability that is not allowed is gray, never an error", () => {
    const { container, unmount } = renderIntoContainer(ladder({}));
    const refused = rowItems(container).filter((item) =>
      item.textContent?.includes("settings.mcp.ladder.mark.refused")
    );
    expect(refused).toHaveLength(20);
    for (const item of refused) {
      const mark = item.querySelector("svg")?.parentElement;
      expect(mark).toHaveClass("text-control-light");
      expect(mark?.className).not.toContain("error");
    }
    unmount();
  });

  test("collapsed, the trigger is the mode's description and nothing else shows", () => {
    const { container, unmount } = renderIntoContainer(
      ladder({ expanded: false })
    );
    expect(container.textContent).toContain(
      "settings.mcp.ladder.summary.read-only"
    );
    expect(container.querySelectorAll("li")).toHaveLength(0);
    expect(container.querySelector("a")).toBeNull();
    unmount();
  });

  test("expanded, each group says how much of it is allowed", () => {
    const { container, unmount } = renderIntoContainer(ladder({}));
    const headings = [...container.querySelectorAll("h3")].map(
      (node) => node.textContent
    );
    expect(headings).toEqual(["settings.mcp.ladder.heading"]);
    expect(
      [...container.querySelectorAll("h4")].map((node) => node.textContent)
    ).toEqual([
      "settings.mcp.ladder.group.databasessettings.mcp.ladder.count(2,5)",
      "settings.mcp.ladder.group.changessettings.mcp.ladder.count(1,6)",
      "settings.mcp.ladder.group.workspacesettings.mcp.ladder.count(3,14)",
      "settings.mcp.ladder.floor.title",
    ]);
    expect(
      container
        .querySelector('[data-testid="mcp-ladder-trigger"]')
        ?.closest("h3")
    ).not.toBeNull();
    expect(container.textContent).not.toContain(
      "settings.mcp.ladder.summary.read-only"
    );
    unmount();
  });

  test("what each row covers is a docs link, not a details control", () => {
    const { container, unmount } = renderIntoContainer(ladder({}));
    const link = container.querySelector("a");
    expect(link?.getAttribute("href")).toBe(
      "https://docs.bytebase.com/integrations/mcp#what-each-mode-allows"
    );
    expect(link?.getAttribute("target")).toBe("_blank");
    expect(link?.textContent).toContain("settings.mcp.ladder.docs-link");
    expect(container.textContent).not.toContain("details");
    expect(container.querySelectorAll("button")).toHaveLength(1);
    unmount();
  });

  test("prioritizes granted capability titles over refused titles", () => {
    const { container, unmount } = renderIntoContainer(ladder({}));
    const allowed = [...container.querySelectorAll("span")].find((node) =>
      node.textContent?.includes("settings.mcp.ladder.row.read-schemas.title")
    );
    const refused = [...container.querySelectorAll("span")].find((node) =>
      node.textContent?.includes("settings.mcp.ladder.row.run-statements.title")
    );

    expect(allowed).toHaveClass("text-main");
    expect(refused).toHaveClass("text-control");
    unmount();
  });

  test("toggling asks the owner rather than keeping its own state", () => {
    const expanded: boolean[] = [];
    const { container, unmount } = renderIntoContainer(
      ladder({ onExpandedChange: (next) => expanded.push(next) })
    );
    act(() => container.querySelector("button")?.click());
    expect(expanded).toEqual([false]);
    unmount();
  });

  test("uses spacing rather than row borders to separate capabilities", () => {
    const { container, unmount } = renderIntoContainer(ladder({}));
    for (const list of container.querySelectorAll("ul")) {
      expect(list).toHaveClass("gap-y-2");
    }
    for (const row of rowItems(container)) {
      expect(row).not.toHaveClass("border-b");
    }
    unmount();
  });

  test("every row states whether it is allowed, not only shows it", () => {
    const { container, unmount } = renderIntoContainer(
      ladder({ mode: MCPSetting_Capability.READ_ONLY })
    );
    const markOf = (rowId: string) => {
      const item = rowItems(container).find((node) =>
        node.textContent?.includes(`row.${rowId}.title`)
      );
      return [...(item?.querySelectorAll("span.sr-only") ?? [])]
        .map((node) => node.textContent)
        .join("");
    };
    expect(markOf("read-schemas")).toBe("settings.mcp.ladder.mark.allowed");
    expect(markOf("propose")).toBe("settings.mcp.ladder.mark.refused");

    const floor = rowItems(container).find((node) =>
      node.textContent?.includes("settings.mcp.ladder.floor.text")
    );
    expect(floor?.querySelector("span.sr-only")?.textContent).toBe(
      "settings.mcp.ladder.mark.refused"
    );
    expect(floor?.textContent).not.toContain("settings.mcp.ladder.tier.");

    // Lucide names each icon in its class, so the glyph is checked by name.
    const iconOf = (rowId: string) =>
      rowItems(container)
        .find((node) => node.textContent?.includes(`row.${rowId}.title`))
        ?.querySelector("svg")
        ?.getAttribute("class");
    expect(iconOf("read-schemas")).toContain("lucide-check");
    expect(iconOf("propose")).toContain("lucide-x");
    expect(floor?.querySelector("svg")?.getAttribute("class")).toContain(
      "lucide-x"
    );
    unmount();
  });
});
