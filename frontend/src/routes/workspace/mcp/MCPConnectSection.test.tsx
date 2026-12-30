import type { ReactElement } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { beforeEach, describe, expect, test, vi } from "vitest";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string) => key }),
  Trans: ({
    i18nKey,
    values,
    components,
  }: {
    i18nKey: string;
    values?: Record<string, string>;
    components?: Record<string, ReactElement>;
  }) => (
    <>
      {[i18nKey, ...Object.values(values ?? {})].join(" ")}
      {Object.entries(components ?? {}).map(([name, element]) => (
        <span key={name} data-trans-component={name}>
          {element}
        </span>
      ))}
    </>
  ),
  initReactI18next: { type: "3rdParty", init: () => {} },
}));

const serverState = vi.hoisted(() => ({
  externalUrl: "https://bb.example.com",
  needConfigureExternalUrl: false,
}));

vi.mock("@/hooks/useAppState", () => ({
  useServerState: () => serverState,
}));

const { MCP_SETUP_GUIDE_URL, MCPConnectSection } = await import(
  "./MCPConnectSection"
);

const PLACEHOLDER = "{https://your-bytebase-url.com}";

const render = (element: ReactElement) => {
  const container = document.createElement("div");
  document.body.appendChild(container);
  const root = createRoot(container);
  act(() => root.render(element));
  return {
    container,
    unmount: () => {
      act(() => root.unmount());
      container.remove();
    },
  };
};

const tabs = (container: HTMLElement) =>
  [...container.querySelectorAll('[role="tab"]')] as HTMLElement[];

const openTab = (container: HTMLElement, title: string) => {
  const tab = tabs(container).find((t) => t.textContent === title);
  if (!tab) throw new Error(`no tab ${title}`);
  act(() => tab.click());
};

const stepOne = (container: HTMLElement) =>
  container.querySelector('[role="tabpanel"]') as HTMLElement;

// Base UI renders only the active panel, so each tab has to be visited.
const eachToolText = (container: HTMLElement) =>
  tabs(container).map((tab) => {
    act(() => tab.click());
    return stepOne(container).querySelector("pre")?.textContent ?? "";
  });

// Tools set up by copying text. VS Code is set up through a link instead.
const copyTabs = (container: HTMLElement) =>
  tabs(container).filter((tab) => tab.textContent !== "VS Code");

const copyButton = (root: HTMLElement) =>
  root.querySelector("button[aria-label]") as HTMLButtonElement;

beforeEach(() => {
  serverState.externalUrl = "https://bb.example.com";
  serverState.needConfigureExternalUrl = false;
});

describe("MCPConnectSection", () => {
  test("offers all tool tabs directly when they fit", () => {
    const { container, unmount } = render(<MCPConnectSection />);
    expect(tabs(container)).toHaveLength(7);
    expect(container.querySelector('[aria-haspopup="menu"]')).toBeNull();
    unmount();
  });

  // Each command was checked against its own CLI: codex takes the name
  // positionally and the address as --url with no --transport, and the Copilot
  // binary is `copilot`, not `gh copilot`.
  test("no command uses a flag its CLI does not have", () => {
    const { container, unmount } = render(<MCPConnectSection />);
    const values = eachToolText(container).filter((value) => value !== "");
    expect(values).toHaveLength(6);
    for (const value of values) {
      expect(value).not.toContain("--name ");
      expect(value).not.toMatch(/^gh /);
      if (value.startsWith("codex ")) {
        expect(value).toContain("--url ");
      } else if (value.includes(" mcp add")) {
        expect(value).not.toContain("--url ");
      }
    }
    unmount();
  });

  // claude_desktop_config.json skips an entry that has a URL and no command,
  // so the entry has to start a local process that forwards to this instance.
  // The package is given by name alone, so npx picks up new versions.
  test("the Claude Desktop entry, pasted after the first brace, starts the npm package with this instance's address", () => {
    const { container, unmount } = render(<MCPConnectSection />);
    openTab(container, "Claude Desktop");
    const panel = stepOne(container);
    const file = '{\n  "preferences": { "menuBarEnabled": true }\n}';
    const pasted = file.replace(
      "{",
      () => `{\n${panel.querySelector("pre")?.textContent}`
    );
    const config = JSON.parse(pasted);

    expect(config.preferences).toEqual({ menuBarEnabled: true });
    expect(config.mcpServers.bytebase).toEqual({
      command: "npx",
      args: ["-y", "@bytebase/bytebase-mcp"],
      env: { BYTEBASE_URL: "https://bb.example.com" },
    });
    unmount();
  });

  // Claude Desktop overwrites a mistake saved while it runs, so quitting comes
  // before the edit.
  test("the Claude Desktop steps open the folder, quit the app, open the file, then paste", () => {
    const { container, unmount } = render(<MCPConnectSection />);
    openTab(container, "Claude Desktop");
    const panel = stepOne(container);
    const steps = [...panel.querySelectorAll("ol > li")].map(
      (step) => step.firstChild?.textContent?.split(" ")[0]
    );

    expect(panel.querySelector("ol > li")?.textContent).toContain(
      "Settings > Desktop app > Extensions Local MCP servers Edit config"
    );
    expect(steps).toEqual([
      "settings.mcp.connect.desktop.open-folder",
      "settings.mcp.connect.desktop.quit",
      "settings.mcp.connect.desktop.open-file",
      "settings.mcp.connect.desktop.add",
    ]);
    unmount();
  });

  // The trailing comma fits a file with other settings. These files need the
  // guide's example, so the tab has to name them.
  test.each([
    ["holds only {}", "{}", "{}"],
    ["already has mcpServers", '{ "mcpServers": { "other": {} } }', "mcpServers"],
  ])("a Claude Desktop file that %s cannot take the paste, and the tab says so", (_, file, named) => {
    const { container, unmount } = render(<MCPConnectSection />);
    openTab(container, "Claude Desktop");
    const panel = stepOne(container);
    const pasted = file.replace(
      "{",
      () => `{\n${panel.querySelector("pre")?.textContent}`
    );
    let bytebase: unknown;
    try {
      bytebase = JSON.parse(pasted).mcpServers.bytebase;
    } catch {
      bytebase = undefined;
    }
    const note = [...panel.querySelectorAll("p")].find((p) =>
      p.textContent?.includes("settings.mcp.connect.desktop.other-file")
    );

    expect(bytebase).toBeUndefined();
    // The exception has to be read before the paste it overrides.
    expect(
      note?.closest("li")?.textContent?.startsWith(
        "settings.mcp.connect.desktop.open-file"
      )
    ).toBe(true);
    expect(note?.querySelector("span")?.textContent?.split(" ")).toContain(
      named
    );
    expect(note?.querySelector("a")?.href).toBe(
      `${MCP_SETUP_GUIDE_URL}#claude-desktop`
    );
    unmount();
  });

  // The replace stands in for a user following step 3 in a file that already
  // lists servers.
  test.each([
    ["is empty", "", ["bytebase"]],
    [
      "already lists servers",
      '{\n  "mcpServers": {\n    "other": { "serverUrl": "https://other.example.com/mcp" }\n  }\n}',
      ["bytebase", "other"],
    ],
  ])("the Antigravity entry, added to a file that %s, points serverUrl at this instance's endpoint", (_, file, servers) => {
    const { container, unmount } = render(<MCPConnectSection />);
    openTab(container, "Antigravity");
    const block = stepOne(container).querySelector("pre")?.textContent ?? "";
    const entry = JSON.parse(block).mcpServers.bytebase;
    const saved =
      file === ""
        ? block
        : file.replace(
            '"mcpServers": {',
            () => `"mcpServers": {"bytebase": ${JSON.stringify(entry)},`
          );
    const config = JSON.parse(saved);

    expect(Object.keys(config.mcpServers).sort()).toEqual(servers);
    expect(config.mcpServers.bytebase).toEqual({
      serverUrl: "https://bb.example.com/mcp",
    });
    unmount();
  });

  test("the Antigravity steps copy the file path, open the file, add the entry, then reopen the app", () => {
    const { container, unmount } = render(<MCPConnectSection />);
    openTab(container, "Antigravity");
    const panel = stepOne(container);
    const steps = [...panel.querySelectorAll("ol > li")];

    expect(
      steps.map((step) => step.firstChild?.textContent?.split(" ")[0])
    ).toEqual([
      "settings.mcp.connect.antigravity.copy-path",
      "settings.mcp.connect.antigravity.open-file",
      "settings.mcp.connect.antigravity.add",
      "settings.mcp.connect.antigravity.restart",
    ]);
    expect(steps[0].textContent).toContain(
      "Plugins Installed MCP Servers Copy Config File Path"
    );
    expect(
      steps[0].querySelector('[data-trans-component="icon"] svg')
    ).not.toBeNull();
    expect(steps[2].querySelector("pre")).not.toBeNull();
    expect(
      [...panel.querySelectorAll("a")].map((a) => a.href)
    ).toContain(`${MCP_SETUP_GUIDE_URL}#antigravity`);
    unmount();
  });

  // The page cannot tell whether VS Code is installed, so the tab offers the
  // install link and points to the guide for the other way.
  test("the VS Code tab offers an install link and its setup guide", () => {
    const { container, unmount } = render(<MCPConnectSection />);
    openTab(container, "VS Code");
    const panel = stepOne(container);
    const [install, guide] = [...panel.querySelectorAll("a")];
    const [scheme, query] = install.getAttribute("href")?.split("?") ?? [];

    expect(scheme).toBe("vscode:mcp/install");
    expect(JSON.parse(decodeURIComponent(query))).toEqual({
      name: "bytebase",
      type: "http",
      url: "https://bb.example.com/mcp",
    });
    expect(guide.href).toBe(`${MCP_SETUP_GUIDE_URL}#vs-code`);
    expect(panel.querySelector("pre")).toBeNull();
    unmount();
  });

  // Each tool starts sign-in its own way; only VS Code and Other ask by
  // themselves the first time they use Bytebase.
  test.each([
    ["Claude Code", "claude-code"],
    ["Claude Desktop", "claude-desktop"],
    ["Codex", "codex"],
    ["Copilot CLI", "copilot-cli"],
    ["Antigravity", "antigravity"],
    ["VS Code", "default"],
    ["settings.mcp.connect.other.tab", "default"],
  ])("the sign-in step for %s says how that tool starts sign-in", (title, key) => {
    const { container, unmount } = render(<MCPConnectSection />);
    openTab(container, title);
    const signIn = [...container.querySelectorAll("p")]
      .map((p) => p.textContent)
      .filter((text) => text?.startsWith("settings.mcp.connect.sign-in."));
    expect(signIn).toEqual([`settings.mcp.connect.sign-in.${key}`]);
    unmount();
  });

  test("links to the setup guide under the title", () => {
    const { container, unmount } = render(<MCPConnectSection />);
    const link = container.querySelector(`a[href="${MCP_SETUP_GUIDE_URL}"]`);
    // On the title's line, it takes room from a narrow column and wraps it.
    expect(
      link?.closest('[data-slot="form-section-description"]')
    ).toBeTruthy();
    unmount();
  });

  describe("with an External URL", () => {
    test("every tool's text carries it and can be copied", () => {
      const { container, unmount } = render(<MCPConnectSection />);
      for (const tab of copyTabs(container)) {
        act(() => tab.click());
        const panel = stepOne(container);
        expect(panel.querySelector("pre")?.textContent).toContain(
          "https://bb.example.com"
        );
        expect(copyButton(panel).disabled).toBe(false);
      }
      expect(container.textContent).not.toContain(
        "settings.mcp.connect.copy-off"
      );
      openTab(container, "VS Code");
      expect(container.textContent).not.toContain(
        "settings.mcp.connect.vscode.off"
      );
      unmount();
    });
  });

  describe("without an External URL", () => {
    beforeEach(() => {
      serverState.externalUrl = "";
      serverState.needConfigureExternalUrl = true;
    });

    test("every tool's text shows the placeholder and cannot be copied, with the reason shown", () => {
      const { container, unmount } = render(<MCPConnectSection />);
      for (const tab of copyTabs(container)) {
        act(() => tab.click());
        const panel = stepOne(container);
        expect(panel.querySelector("pre")?.textContent).toContain(PLACEHOLDER);
        expect(copyButton(panel).disabled).toBe(true);
        expect(panel.textContent).toContain("settings.mcp.connect.copy-off");
      }
      unmount();
    });

    test("no link carries the placeholder, and install is a disabled button with the reason shown", () => {
      const { container, unmount } = render(<MCPConnectSection />);
      openTab(container, "VS Code");
      const panel = stepOne(container);

      for (const link of container.querySelectorAll("a")) {
        expect(decodeURIComponent(link.getAttribute("href") ?? "")).not.toContain(
          PLACEHOLDER
        );
      }
      const install = [...panel.querySelectorAll("button")].find((button) =>
        button.textContent?.includes("settings.mcp.connect.vscode.install")
      );
      expect(install?.disabled).toBe(true);
      expect(panel.textContent).toContain("settings.mcp.connect.vscode.off");
      unmount();
    });

    test("the first prompt holds no address and stays copyable", () => {
      const { container, unmount } = render(<MCPConnectSection />);
      const prompt = [...container.querySelectorAll("pre")].find(
        (pre) => pre.textContent === "settings.mcp.first-prompt.example"
      );
      const block = prompt?.parentElement as HTMLElement;
      expect(copyButton(block).disabled).toBe(false);
      unmount();
    });
  });
});
