import type { ReactElement } from "react";
import { within } from "@testing-library/react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, describe, expect, test, vi } from "vitest";
import {
  MCP_CAPABILITY_ROWS,
  servedRows,
} from "@/components/mcp/mcpCapabilityRows";
import type { MCPMode } from "@/components/mcp/mcpPolicy";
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
  mode = MCPSetting_Capability.READ_ONLY,
  ...props
}: Partial<Parameters<typeof MCPCapabilityLadder>[0]> & { mode?: MCPMode }) => (
  <MCPCapabilityLadder
    allowed={servedRows(mode)}
    expanded={true}
    onExpandedChange={() => undefined}
    showRefused={false}
    onShowRefusedChange={() => undefined}
    {...props}
  />
);

const rowItems = (container: HTMLElement) => [
  ...container.querySelectorAll("li"),
];

const idOf = (item: HTMLElement) =>
  item.textContent?.includes("settings.mcp.ladder.floor.text")
    ? "floor"
    : MCP_CAPABILITY_ROWS.find((row) =>
        item.textContent?.includes(`row.${row.id}.title`)
      )?.id;

const marked = (container: HTMLElement, mark: "allowed" | "refused") =>
  rowItems(container).filter((item) =>
    item.textContent?.includes(`settings.mcp.ladder.mark.${mark}`)
  );

const READ_IDS = [
  "read-schemas",
  "run-queries",
  "read-changes",
  "read-workspace",
  "read-audit-log",
  "read-policies",
];

describe("MCPCapabilityLadder", () => {
  afterEach(() => {
    document.body.innerHTML = "";
  });

  test("the fold line is a short title and a count, the same folded and unfolded", () => {
    for (const expanded of [false, true]) {
      const { container, unmount } = renderIntoContainer(ladder({ expanded }));
      const [heading, ...rest] = container.querySelectorAll("h3");
      expect(rest).toHaveLength(0);
      expect(heading.textContent).toBe(
        "settings.mcp.ladder.heading settings.mcp.ladder.total(6,25)"
      );
      const trigger = heading.querySelector("button");
      expect(trigger).toHaveAttribute("aria-expanded", String(expanded));
      expect(trigger?.firstElementChild?.querySelector("svg")).not.toBeNull();
      expect(rowItems(container).length > 0).toBe(expanded);
      expect(container.querySelector("a") !== null).toBe(expanded);
      unmount();
    }
  });

  test("unfolded, it lists the allowed rows only, in their groups", () => {
    const { container, unmount } = renderIntoContainer(ladder({}));
    expect(rowItems(container).map(idOf)).toEqual(READ_IDS);
    expect(marked(container, "allowed")).toHaveLength(6);
    expect(
      [...container.querySelectorAll("h4")].map((node) => node.textContent)
    ).toEqual([
      "settings.mcp.ladder.group.databases settings.mcp.ladder.count(2,5)",
      "settings.mcp.ladder.group.changes settings.mcp.ladder.count(1,6)",
      "settings.mcp.ladder.group.workspace settings.mcp.ladder.count(3,14)",
    ]);
    expect(container.textContent).not.toContain("settings.mcp.ladder.floor");
    unmount();
  });

  test("the switch adds what is not allowed under each group's allowed rows, then the floor", () => {
    const { container, unmount } = renderIntoContainer(
      ladder({ showRefused: true })
    );
    const groups = [...container.querySelectorAll("section")].map((group) =>
      [...group.querySelectorAll("li")].map(idOf)
    );
    expect(groups).toEqual([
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
    ]);
    expect(marked(container, "allowed").map(idOf)).toEqual(READ_IDS);
    expect(marked(container, "refused")).toHaveLength(20);
    unmount();
  });

  test("the switch sits above the rows and asks the owner", () => {
    const asked: boolean[] = [];
    const { container, unmount } = renderIntoContainer(
      ladder({ onShowRefusedChange: (next) => asked.push(next) })
    );
    const control = within(container).getByRole("switch", {
      name: "settings.mcp.ladder.show-refused(19)",
    });
    expect(
      control.compareDocumentPosition(rowItems(container)[0]) &
        Node.DOCUMENT_POSITION_FOLLOWING
    ).toBeTruthy();
    act(() => control.click());
    expect(asked).toEqual([true]);
    unmount();
  });

  test("with every row allowed, there is no switch and nothing not allowed", () => {
    const { container, unmount } = renderIntoContainer(
      ladder({ mode: MCPSetting_Capability.READ_WRITE, showRefused: true })
    );
    expect(marked(container, "allowed")).toHaveLength(25);
    expect(marked(container, "refused")).toEqual([]);
    expect(within(container).queryByRole("switch")).toBeNull();
    unmount();
  });

  test("a Customized policy lists its own rows and says how many", () => {
    const { container, unmount } = renderIntoContainer(
      ladder({
        allowed: servedRows(MCPSetting_Capability.CUSTOMIZED, [
          MCPSetting_Customized_Row.READ_WORKSPACE,
          MCPSetting_Customized_Row.PROPOSE_CHANGES,
        ]),
      })
    );
    expect(rowItems(container).map(idOf)).toEqual([
      "propose",
      "read-workspace",
    ]);
    expect(container.textContent).toContain("settings.mcp.ladder.total(2,25)");
    // Database access allows none, and has no list to announce.
    for (const list of container.querySelectorAll("ul")) {
      expect(list.children.length).toBeGreaterThan(0);
    }
    unmount();
  });

  test("the tier tag rides the allowed rows only", () => {
    const { container, unmount } = renderIntoContainer(
      ladder({ showRefused: true })
    );
    for (const item of marked(container, "allowed")) {
      expect(item.textContent).toContain("settings.mcp.ladder.tier.read");
    }
    for (const item of marked(container, "refused")) {
      expect(item.textContent).not.toContain("settings.mcp.ladder.tier.");
    }
    unmount();
  });

  test("what is not allowed is gray, never an error", () => {
    const { container, unmount } = renderIntoContainer(
      ladder({ showRefused: true })
    );
    const iconAndText = (item: HTMLElement) => {
      const icon = item.querySelector("svg");
      return [icon, icon?.parentElement, icon?.parentElement?.nextElementSibling];
    };
    for (const item of marked(container, "refused")) {
      const [icon, mark, text] = iconAndText(item);
      expect(icon).toHaveClass("lucide-x");
      expect(mark).toHaveClass("text-control-light");
      expect(mark?.className).not.toContain("error");
      expect(text).toHaveClass("text-control-light");
    }
    for (const item of marked(container, "allowed")) {
      const [icon, , text] = iconAndText(item);
      expect(icon).toHaveClass("lucide-check");
      expect(text).toHaveClass("text-main");
    }
    unmount();
  });

  test("what each row covers is a docs link", () => {
    const { container, unmount } = renderIntoContainer(ladder({}));
    const link = container.querySelector("a");
    expect(link?.getAttribute("href")).toBe(
      "https://docs.bytebase.com/integrations/mcp#what-each-mode-allows"
    );
    expect(link?.getAttribute("target")).toBe("_blank");
    expect(link?.textContent).toContain("settings.mcp.ladder.docs-link");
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
});
