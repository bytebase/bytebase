import { beforeEach, describe, expect, test, vi } from "vitest";
import {
  createMonacoDiffEditor,
  createMonacoEditor,
  getResolvedTheme,
} from "./core";

const mocks = vi.hoisted(() => {
  const readOnlyContribution = { dispose: vi.fn() };
  const editorIPadKeyboardContribution = { dispose: vi.fn() };
  const originalEditorIPadKeyboardContribution = { dispose: vi.fn() };
  const modifiedEditorIPadKeyboardContribution = { dispose: vi.fn() };
  const editor = {
    getContribution: vi.fn((id: string) =>
      id === "editor.contrib.iPadShowKeyboard"
        ? editorIPadKeyboardContribution
        : readOnlyContribution
    ),
  };
  const originalEditor = {
    getContribution: vi.fn((id: string) =>
      id === "editor.contrib.iPadShowKeyboard"
        ? originalEditorIPadKeyboardContribution
        : readOnlyContribution
    ),
  };
  const modifiedEditor = {
    getContribution: vi.fn((id: string) =>
      id === "editor.contrib.iPadShowKeyboard"
        ? modifiedEditorIPadKeyboardContribution
        : readOnlyContribution
    ),
  };
  const diffEditor = {
    getOriginalEditor: vi.fn(() => originalEditor),
    getModifiedEditor: vi.fn(() => modifiedEditor),
  };
  const monaco = {
    // `loadMonacoEditor` unbinds Cmd/Ctrl+L on load; the mock must expose the
    // keybinding API it touches or every editor-creating test throws on load.
    KeyMod: { CtrlCmd: 2048 },
    KeyCode: { KeyL: 42 },
    editor: {
      create: vi.fn(() => editor),
      createDiffEditor: vi.fn(() => diffEditor),
      addKeybindingRule: vi.fn(),
      remeasureFonts: vi.fn(),
    },
  };
  return {
    diffEditor,
    editor,
    editorIPadKeyboardContribution,
    modifiedEditor,
    modifiedEditorIPadKeyboardContribution,
    monaco,
    originalEditor,
    originalEditorIPadKeyboardContribution,
    readOnlyContribution,
  };
});

vi.mock("./services", () => ({
  initializeMonacoServices: vi.fn(async () => undefined),
}));

// The theme enumeration the editor registers on init.
vi.mock("./editorThemes", () => ({
  BUILTIN_EDITOR_THEMES: [{ id: "vs", label: "Light", type: "light" }],
  getAvailableEditorThemes: vi.fn(async () => [
    { id: "Dark Modern", label: "Dark Modern", type: "dark" },
    { id: "Light Modern", label: "Light Modern", type: "light" },
  ]),
}));

vi.mock("monaco-editor", () => mocks.monaco);

vi.mock("@/utils", () => ({
  defer: <T>() => {
    let resolve!: (value: T | PromiseLike<T>) => void;
    let reject!: (reason?: unknown) => void;
    const promise = new Promise<T>((resolvePromise, rejectPromise) => {
      resolve = resolvePromise;
      reject = rejectPromise;
    });
    return { promise, reject, resolve };
  },
}));

describe("monaco core", () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  test("opens both editors before the mono font loads and refreshes cached metrics on swap", async () => {
    vi.resetModules();
    const core = await import("./core");
    const family = '"Test Mono", monospace';
    const root = document.documentElement;
    root.style.setProperty("--font-mono", family);
    const fonts = Object.getOwnPropertyDescriptor(document, "fonts");
    const pending = Promise.withResolvers<FontFace[]>();
    const load = vi.fn(() => pending.promise);
    Object.defineProperty(document, "fonts", {
      configurable: true,
      value: { load },
    });
    try {
      const container = document.createElement("div");
      await core.createMonacoEditor({ container });
      await core.createMonacoDiffEditor({ container });
      const options = expect.objectContaining({
        fontFamily: family,
        fontSize: 14,
        lineHeight: 24,
      });
      expect(mocks.monaco.editor.create).toHaveBeenCalledWith(
        container,
        options
      );
      expect(mocks.monaco.editor.createDiffEditor).toHaveBeenCalledWith(
        container,
        options
      );
      expect(load).toHaveBeenCalledWith(`14px ${family}`);
      expect(mocks.monaco.editor.remeasureFonts).not.toHaveBeenCalled();
      pending.resolve([]);
      await pending.promise;
      expect(mocks.monaco.editor.remeasureFonts).toHaveBeenCalledOnce();
    } finally {
      root.style.removeProperty("--font-mono");
      if (fonts) Object.defineProperty(document, "fonts", fonts);
      else Reflect.deleteProperty(document, "fonts");
    }
  });

  test("disables native EditContext for standalone editors", async () => {
    const container = document.createElement("div");

    await createMonacoEditor({ container });

    expect(mocks.monaco.editor.create).toHaveBeenCalledWith(
      container,
      expect.objectContaining({
        editContext: false,
      })
    );
  });

  test("disables native EditContext for diff editors", async () => {
    const container = document.createElement("div");

    await createMonacoDiffEditor({ container });

    expect(mocks.monaco.editor.createDiffEditor).toHaveBeenCalledWith(
      container,
      expect.objectContaining({
        editContext: false,
      })
    );
  });

  test("disables the iPad keyboard overlay for standalone editors", async () => {
    await createMonacoEditor({ container: document.createElement("div") });

    expect(mocks.editor.getContribution).toHaveBeenCalledWith(
      "editor.contrib.iPadShowKeyboard"
    );
    expect(mocks.editorIPadKeyboardContribution.dispose).toHaveBeenCalledOnce();
  });

  test("disables the iPad keyboard overlay for both diff editors", async () => {
    await createMonacoDiffEditor({ container: document.createElement("div") });

    expect(mocks.originalEditor.getContribution).toHaveBeenCalledWith(
      "editor.contrib.iPadShowKeyboard"
    );
    expect(mocks.modifiedEditor.getContribution).toHaveBeenCalledWith(
      "editor.contrib.iPadShowKeyboard"
    );
    expect(
      mocks.originalEditorIPadKeyboardContribution.dispose
    ).toHaveBeenCalledOnce();
    expect(
      mocks.modifiedEditorIPadKeyboardContribution.dispose
    ).toHaveBeenCalledOnce();
  });

  test("getResolvedTheme allows enumerated themes and falls back by type", async () => {
    // Creating any editor runs registerEditorThemes, adding the enumerated
    // themes to the allowlist + recording each one's light/dark fallback.
    await createMonacoEditor({ container: document.createElement("div") });

    // Enumerated + standalone built-ins are applied as-is.
    expect(getResolvedTheme("Dark Modern")).toBe("Dark Modern");
    expect(getResolvedTheme("vs-dark")).toBe("vs-dark");
    // An unregistered id falls back to `vs` (the default).
    expect(getResolvedTheme("Nonexistent")).toBe("vs");
    expect(getResolvedTheme()).toBe("vs");
  });
});
