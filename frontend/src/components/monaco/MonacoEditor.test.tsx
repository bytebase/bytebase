import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { MonacoEditor } from "./MonacoEditor";
import { ReadonlyMonaco } from "./ReadonlyMonaco";
import { MonacoThemeContext } from "./theme";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => {
  const connectionSnapshot = {
    state: "ready",
    heartbeat: {
      counter: 1,
      timer: undefined,
      timestamp: 1_714_000_000_000,
    },
  };
  const connectionListeners = new Set<() => void>();
  const model = {
    uri: {
      toString: () => "file:///test.sql",
    },
    getLanguageId: () => "sql",
    getValue: () => "select 1",
    getValueInRange: () => "",
    getAllDecorations: () => [],
  };
  const subscription = { dispose: vi.fn() };
  const handlers = {
    modelContent: undefined as (() => void) | undefined,
  };
  const editor = {
    addAction: vi.fn(() => subscription),
    createDecorationsCollection: vi.fn(() => ({ clear: vi.fn() })),
    deltaDecorations: vi.fn(() => []),
    dispose: vi.fn(),
    focus: vi.fn(),
    getContentHeight: vi.fn(() => 120),
    getModel: vi.fn(() => model),
    getPosition: vi.fn(() => null),
    getSelection: vi.fn(() => null),
    getValue: vi.fn(() => "select 1"),
    onDidChangeCursorPosition: vi.fn(() => subscription),
    onDidChangeCursorSelection: vi.fn(() => subscription),
    onDidChangeModel: vi.fn(() => subscription),
    onDidChangeModelContent: vi.fn((handler: () => void) => {
      handlers.modelContent = handler;
      return subscription;
    }),
    onDidContentSizeChange: vi.fn(() => subscription),
    setModel: vi.fn(),
    setValue: vi.fn(),
    updateOptions: vi.fn(),
  };
  return {
    connectionSnapshot,
    connectionListeners,
    currentWebSocket: undefined as
      | {
          addEventListener: ReturnType<typeof vi.fn>;
          removeEventListener: ReturnType<typeof vi.fn>;
        }
      | undefined,
    editor,
    handlers,
    model,
    setTheme: vi.fn(),
    subscription,
  };
});

vi.mock("react-i18next", () => {
  const t = (key: string, params?: Record<string, string>) => {
    const translations: Record<string, string> = {
      "sql-editor.web-socket.connection-status.title": "Language server",
      "sql-editor.web-socket.connection-status.connected": "connected",
      "sql-editor.web-socket.connection-status.last-heartbeat":
        "Last heartbeat at {{time}}",
    };
    return (translations[key] ?? key).replace("{{time}}", params?.time ?? "");
  };
  return { useTranslation: () => ({ t }) };
});

vi.mock("@/components/ui/tooltip", () => ({
  Tooltip: ({
    children,
    content,
  }: {
    children: React.ReactNode;
    content: React.ReactNode;
  }) => (
    <div data-testid="tooltip">
      {children}
      <div data-testid="tooltip-content">{content}</div>
    </div>
  ),
}));

vi.mock("@/types", () => ({
  UNKNOWN_ID: "UNKNOWN_ID",
}));

vi.mock("@/utils", () => ({
  extractDatabaseResourceName: (name: string) => ({
    databaseName: name.match(/\/databases\/([^/]+)/)?.[1] ?? "",
  }),
  extractInstanceResourceName: (name: string) =>
    name.match(/\/instances\/([^/]+)/)?.[1] ??
    name.match(/^instances\/([^/]+)/)?.[1] ??
    "",
  formatAbsoluteDateTime: () => "2024-04-25 12:26:40",
  isDev: () => true,
}));

vi.mock("@/utils/v1/position", () => ({
  batchConvertPositionToMonacoPosition: vi.fn(() => []),
}));

vi.mock("./core", () => ({
  createMonacoEditor: vi.fn(async () => mocks.editor),
  getResolvedTheme: vi.fn((theme = "vs") => theme),
  loadMonacoEditor: vi.fn(async () => ({
    editor: {
      EditorOption: {
        readOnly: 1,
      },
      setTheme: mocks.setTheme,
      TrackedRangeStickiness: {
        AlwaysGrowsWhenTypingAtEdges: 1,
      },
    },
    KeyCode: {
      KeyF: 1,
    },
    KeyMod: {
      Alt: 1,
      Shift: 2,
    },
    Range: vi.fn(),
  })),
  setMonacoModelLanguage: vi.fn(async () => undefined),
}));

vi.mock("./lsp-client", () => ({
  ensureLSPConnection: vi.fn(async () => ({})),
  executeCommand: vi.fn(async () => undefined),
  getConnectionStateSnapshot: vi.fn(() => mocks.connectionSnapshot),
  getConnectionWebSocket: vi.fn(() =>
    mocks.currentWebSocket
      ? Promise.resolve(mocks.currentWebSocket as unknown as WebSocket)
      : undefined
  ),
  initializeLSPClient: vi.fn(async () => ({})),
  subscribeConnectionState: vi.fn((listener: () => void) => {
    mocks.connectionListeners.add(listener);
    return () => {
      mocks.connectionListeners.delete(listener);
    };
  }),
}));

vi.mock("./text-model", () => ({
  getUriByFilename: vi.fn(async (filename: string) => ({
    toString: () => `file:///${filename}`,
  })),
  getOrCreateTextModel: vi.fn(async () => mocks.model),
  restoreViewState: vi.fn(),
  storeViewState: vi.fn(),
}));

vi.mock("./utils", () => ({
  buildAdviceHoverMessage: vi.fn(() => ""),
  configureMonacoMessages: vi.fn(),
  extensionNameOfLanguage: vi.fn(() => "sql"),
  formatEditorContent: vi.fn(async () => undefined),
  trySetContentWithUndo: vi.fn(),
}));

const renderIntoContainer = async (
  element: ReturnType<typeof createElement>
) => {
  const container = document.createElement("div");
  const root = createRoot(container);

  await act(async () => {
    root.render(element);
  });
  // The init effect awaits several times before it flips `ready`, which gates
  // the LSP status corner. Wait for the editor to report it rather than for a
  // fixed tick, which only usually outlasts that chain.
  for (let tick = 0; tick < 50; tick++) {
    if (
      container
        .querySelector("[data-testid='monaco-editor']")
        ?.getAttribute("data-ready") === "true"
    ) {
      break;
    }
    await new Promise((resolve) => setTimeout(resolve, 0));
  }

  return {
    container,
    unmount: () =>
      act(() => {
        root.unmount();
      }),
  };
};

beforeEach(() => {
  vi.clearAllMocks();
  mocks.connectionSnapshot = {
    heartbeat: {
      counter: 1,
      timer: undefined,
      timestamp: 1_714_000_000_000,
    },
    state: "ready",
  };
  mocks.connectionListeners.clear();
  mocks.currentWebSocket = undefined;
  mocks.handlers.modelContent = undefined;
});

const createWebSocket = () => ({
  addEventListener: vi.fn(),
  removeEventListener: vi.fn(),
});

const setConnectionState = (state: typeof mocks.connectionSnapshot.state) => {
  mocks.connectionSnapshot = {
    ...mocks.connectionSnapshot,
    state,
  };
};

const notifyConnectionState = async () => {
  act(() => {
    mocks.connectionListeners.forEach((listener) => listener());
  });
  await new Promise((resolve) => setTimeout(resolve, 0));
  await new Promise((resolve) => setTimeout(resolve, 0));
};

describe("MonacoEditor", () => {
  test("keeps the shared view icon masks when another editor closes", async () => {
    const first = await renderIntoContainer(
      createElement(MonacoEditor, { content: "select 1" })
    );
    const second = await renderIntoContainer(
      createElement(MonacoEditor, { content: "select 2" })
    );
    first.unmount();
    try {
      const styles = document.querySelectorAll<HTMLStyleElement>(
        "#bb-react-monaco-suggest-icons"
      );
      expect(styles).toHaveLength(1);
      const rules = Array.from(styles[0].sheet!.cssRules).filter(
        (rule): rule is CSSStyleRule =>
          rule instanceof CSSStyleRule &&
          rule.selectorText.includes(".codicon-symbol-variable")
      );
      for (const pseudo of ["::before", "::after"]) {
        const mask = rules.find(
          (rule) =>
            rule.selectorText.endsWith(pseudo) &&
            rule.style.getPropertyValue("mask-image")
        );
        expect(mask?.style.getPropertyValue("background-color")).toContain(
          "var(--vscode-editorSuggestWidget-"
        );
      }
    } finally {
      second.unmount();
    }
  });

  test.each(["vs-dark", "Dark Modern"])(
    "keeps the inherited %s theme when a readonly viewer opens",
    async (theme) => {
      const { createMonacoEditor } = await import("./core");
      const { unmount } = await renderIntoContainer(
        createElement(
          MonacoThemeContext.Provider,
          { value: theme },
          createElement(ReadonlyMonaco, {
            content: "CREATE TABLE notes (id INT);",
            options: { automaticLayout: true },
          })
        )
      );

      try {
        expect(createMonacoEditor).toHaveBeenCalledWith(
          expect.objectContaining({
            options: expect.objectContaining({ theme }),
          })
        );
        expect(mocks.setTheme).toHaveBeenLastCalledWith(theme);
      } finally {
        unmount();
      }
    }
  );

  test("keeps explicit editor themes ahead of the inherited default", async () => {
    const { unmount } = await renderIntoContainer(
      createElement(
        MonacoThemeContext.Provider,
        { value: "vs-dark" },
        createElement(ReadonlyMonaco, {
          content: "select 1",
          options: { theme: "Light Modern" },
        })
      )
    );

    expect(mocks.setTheme).toHaveBeenLastCalledWith("Light Modern");

    unmount();
  });

  test("defaults to the light theme outside a themed scope", async () => {
    const { unmount } = await renderIntoContainer(
      createElement(ReadonlyMonaco, { content: "select 1" })
    );

    expect(mocks.setTheme).toHaveBeenLastCalledWith("vs");

    unmount();
  });

  test("keeps the legacy heartbeat interpolation text", () => {
    const locale = JSON.parse(
      readFileSync(resolve("src/locales/en-US.json"), "utf-8")
    ) as {
      "sql-editor": {
        "web-socket": {
          "connection-status": {
            "last-heartbeat": string;
          };
        };
      };
    };

    expect(
      locale["sql-editor"]["web-socket"]["connection-status"]["last-heartbeat"]
    ).toBe("Last heartbeat at {{time}}");
  });

  test("shows the LSP connection status tooltip content", async () => {
    const { container, unmount } = await renderIntoContainer(
      createElement(MonacoEditor, {
        content: "select 1",
        enableDecorations: true,
      })
    );

    expect(
      container.querySelector("[data-testid='tooltip-content']")
    ).toHaveTextContent("Language server");
    expect(
      container.querySelector("[data-testid='tooltip-content']")
    ).toHaveTextContent("connected");
    expect(
      container.querySelector("[data-testid='tooltip-content']")
    ).toHaveTextContent("Last heartbeat at 2024-04-25 12:26:40");

    unmount();
  });

  test("hides the LSP connection status tooltip when LSP is disabled", async () => {
    const { container, unmount } = await renderIntoContainer(
      createElement(MonacoEditor, {
        content: "select 1",
      })
    );

    expect(container.querySelector("[data-testid='tooltip']")).toBeNull();

    unmount();
  });

  test("rebinds statement-range listener when the LSP socket recovers", async () => {
    const firstWebSocket = createWebSocket();
    const recoveredWebSocket = createWebSocket();
    mocks.currentWebSocket = firstWebSocket;

    const { unmount } = await renderIntoContainer(
      createElement(MonacoEditor, {
        content: "select 1",
        enableDecorations: true,
      })
    );

    expect(firstWebSocket.addEventListener).toHaveBeenCalledWith(
      "message",
      expect.any(Function)
    );

    setConnectionState("closed");
    await notifyConnectionState();
    expect(firstWebSocket.removeEventListener).toHaveBeenCalledWith(
      "message",
      expect.any(Function)
    );

    mocks.currentWebSocket = recoveredWebSocket;
    setConnectionState("ready");
    await notifyConnectionState();

    expect(recoveredWebSocket.addEventListener).toHaveBeenCalledWith(
      "message",
      expect.any(Function)
    );

    unmount();
  });

  test("resends LSP metadata when the connection recovers", async () => {
    const { executeCommand } = await import("./lsp-client");
    setConnectionState("closed");

    const { unmount } = await renderIntoContainer(
      createElement(MonacoEditor, {
        autoCompleteContext: {
          database: "instances/prod/databases/db",
          instance: "instances/prod",
          scene: "query",
          schema: "public",
        },
        content: "select 1",
      })
    );

    await new Promise((resolve) => setTimeout(resolve, 600));
    expect(executeCommand).not.toHaveBeenCalled();

    setConnectionState("ready");
    await notifyConnectionState();
    await new Promise((resolve) => setTimeout(resolve, 600));

    expect(executeCommand).toHaveBeenCalledWith(
      expect.anything(),
      "setMetadata",
      [
        expect.objectContaining({
          databaseName: "db",
          documentUri: expect.stringContaining("file:///"),
          instanceId: "instances/prod",
          scene: "query",
          schema: "public",
        }),
      ]
    );

    unmount();
  });

  test("preserves project instance names in LSP metadata", async () => {
    const { executeCommand } = await import("./lsp-client");

    const { unmount } = await renderIntoContainer(
      createElement(MonacoEditor, {
        autoCompleteContext: {
          database: "projects/project/instances/instance/databases/db",
          instance: "projects/project/instances/instance",
        },
        content: "select 1",
      })
    );

    await new Promise((resolve) => setTimeout(resolve, 600));

    expect(executeCommand).toHaveBeenCalledWith(
      expect.anything(),
      "setMetadata",
      [
        expect.objectContaining({
          databaseName: "db",
          instanceId: "projects/project/instances/instance",
        }),
      ]
    );

    unmount();
  });
});
