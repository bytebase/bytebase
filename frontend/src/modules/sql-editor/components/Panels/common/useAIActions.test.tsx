import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import type { MonacoModule } from "@/components/monaco/types";
import { useAIActions } from "./useAIActions";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  handoff: vi.fn(() => true),
  aiEnabled: true as boolean | undefined,
  getSettingByName: vi.fn<() => unknown>(),
  getOrFetchSettingByName: vi.fn().mockResolvedValue(undefined),
}));

vi.mock("@/modules/sql-editor/model/agentHandoff", () => ({ handoffSqlEditorAction: mocks.handoff }));

vi.mock("react-i18next", () => ({
  useTranslation: () => ({
    t: (key: string) =>
      ({
        "plugin.ai.actions.explain-code": "Explain code",
        "plugin.ai.actions.find-problems": "Find problems",
        "plugin.ai.actions.new-chat-using-selection":
          "New chat using selection",
      })[key] ?? key,
  }),
}));

vi.mock("@/stores/app", () => {
  type AppStoreStub = {
    serverInfo: { aiEnabled: boolean | undefined };
    getOrFetchSettingByName: typeof mocks.getOrFetchSettingByName;
    getSettingByName: typeof mocks.getSettingByName;
  };
  const state = {
    get serverInfo() {
      return { aiEnabled: mocks.aiEnabled };
    },
    getOrFetchSettingByName: mocks.getOrFetchSettingByName,
    getSettingByName: mocks.getSettingByName,
  } satisfies AppStoreStub;
  return {
    useAppStore: (selector: (state: AppStoreStub) => unknown) => selector(state),
  };
});

const roots: ReturnType<typeof createRoot>[] = [];

beforeEach(() => {
  mocks.aiEnabled = true;
  mocks.getSettingByName.mockReturnValue({
    value: { value: { case: "ai", value: { enabled: true } } },
  });
});

afterEach(() => {
  for (const root of roots) {
    act(() => root.unmount());
  }
  roots.length = 0;
  vi.clearAllMocks();
});

describe("useAIActions", () => {
  test.each([undefined, { value: { value: { case: "ai", value: { enabled: false } } } }])(
    "registers Agent actions from public readiness without reading private settings (%s)",
    (setting) => {
      mocks.getSettingByName.mockReturnValue(setting);
      const addAction = vi.fn(() => ({ dispose: vi.fn() }));
      const editor = {
        addAction,
        createContextKey: vi.fn(() => ({ set: vi.fn() })),
        getModel: () => ({ getLanguageId: () => "sql", getValue: () => "SELECT 1" }),
        getSelection: () => null,
        onDidChangeCursorSelection: () => ({ dispose: vi.fn() }),
        onDidChangeModelContent: () => ({ dispose: vi.fn() }),
      };
      const root = createRoot(document.createElement("div"));
      roots.push(root);
      function Host() {
        useAIActions({
          monaco: {} as MonacoModule,
          editor: editor as never,
          actions: ["explain-code", "find-problems", "new-chat"],
        });
        return null;
      }

      act(() => root.render(<Host />));

      expect(addAction).toHaveBeenCalledTimes(3);
      expect(mocks.getSettingByName).not.toHaveBeenCalled();
      expect(mocks.getOrFetchSettingByName).not.toHaveBeenCalled();
    }
  );

  test.each([false, undefined])(
    "does not register actions when public readiness is %s despite enabled private settings",
    (aiEnabled) => {
      mocks.aiEnabled = aiEnabled;
      const addAction = vi.fn(() => ({ dispose: vi.fn() }));
      const editor = {
        addAction,
        createContextKey: vi.fn(() => ({ set: vi.fn() })),
        getModel: () => ({ getLanguageId: () => "sql", getValue: () => "SELECT 1" }),
        getSelection: () => null,
        onDidChangeCursorSelection: () => ({ dispose: vi.fn() }),
        onDidChangeModelContent: () => ({ dispose: vi.fn() }),
      };
      const root = createRoot(document.createElement("div"));
      roots.push(root);
      function Host() {
        useAIActions({
          monaco: {} as MonacoModule,
          editor: editor as never,
          actions: ["explain-code"],
        });
        return null;
      }

      act(() => root.render(<Host />));

      expect(addAction).not.toHaveBeenCalled();
      expect(mocks.getSettingByName).not.toHaveBeenCalled();
      expect(mocks.getOrFetchSettingByName).not.toHaveBeenCalled();
    }
  );

  test("identifies every editor context-menu action as AI", () => {
    const addAction = vi.fn((_action: { id: string; label: string; run: () => void }) => ({
      dispose: vi.fn(),
    }));
    const disposable = () => ({ dispose: vi.fn() });
    let selection = "SELECT 1";
    const editor = {
      addAction,
      createContextKey: vi.fn(() => ({ set: vi.fn() })),
      getModel: () => ({
        getLanguageId: () => "sql",
        getValue: () => "SELECT 1",
        getValueInRange: () => selection,
      }),
      getSelection: () => ({}),
      onDidChangeCursorSelection: disposable,
      onDidChangeModelContent: disposable,
    };
    const monaco = {} as MonacoModule;
    const activeStatement = () => "SELECT 2";
    const container = document.createElement("div");
    const root = createRoot(container);
    roots.push(root);

    function Host() {
      useAIActions({
        monaco,
        editor: editor as never,
        actions: ["explain-code", "find-problems", "new-chat"],
        activeStatement,
      });
      return null;
    }

    act(() => root.render(<Host />));

    expect(addAction.mock.calls.map(([action]) => action)).toMatchObject([
      {
        id: "explain-code",
        label: "[AI] Explain code",
        contextMenuGroupId: "2_ai_assistant",
      },
      {
        id: "find-problems",
        label: "[AI] Find problems",
        contextMenuGroupId: "2_ai_assistant",
      },
      {
        id: "new-chat-using-selection",
        label: "[AI] New chat using selection",
        contextMenuGroupId: "2_ai_assistant",
      },
    ]);
    const [explain, find, draft] = addAction.mock.calls.map(([action]) => action);
    explain.run();
    draft.run();
    selection = "";
    find.run();
    draft.run();
    expect(mocks.handoff.mock.calls).toEqual([
      ["explain-code", "SELECT 1", "Explain code"],
      ["new-chat", "SELECT 1", "New chat using selection"],
      ["find-problems", "SELECT 2", "Find problems"],
    ]);
  });
});
