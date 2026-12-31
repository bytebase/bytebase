import { within } from "@testing-library/react";
import { act, createRef, type ReactElement } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => {
  return {
    isSaaSMode: false,
    profile: {
      sqlEditorThemeId: "",
      sqlEditorCustomTheme: undefined as
        | undefined
        | {
            id: string;
            name: string;
            monacoBase: string;
            tokens: Record<string, unknown>;
          },
      sqlResultSize: 0n,
      queryTimeout: undefined as undefined | { seconds: bigint },
    },
    policy: {
      disableCopyData: false,
      allowAdminDataSource: false,
      maximumResultRows: 0n,
      disableDownload: false,
    },
    updateWorkspaceProfile: vi.fn(
      async (_params: {
        payload: {
          sqlEditorThemeId?: string;
          sqlEditorCustomTheme?: {
            id: string;
            name: string;
            tokens: Record<string, unknown>;
          };
        };
        updateMask: { paths: string[] };
      }) => {}
    ),
    upsertPolicy: vi.fn(async (_params: unknown) => {}),
    getOrFetchPolicyByParentAndType: vi.fn(async (_params: unknown) => {}),
    hasWorkspacePermissionV2: vi.fn((_permission: string) => true),
  };
});

vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string) => key }),
  // ThemePreview embeds MonacoEditor, whose transitive imports initialize the
  // shared react-i18next instance.
  initReactI18next: { type: "3rdParty", init: () => {} },
}));

vi.mock("@/utils", async () => ({
  ...(await import("@/utils/css")),
  hasWorkspacePermissionV2: mocks.hasWorkspacePermissionV2,
}));

vi.mock("@/hooks/useAppState", () => ({
  usePlanFeature: () => true,
  useServerState: () => ({ isSaaSMode: mocks.isSaaSMode }),
  useWorkspaceResourceName: () => "workspaces/-",
}));

vi.mock("@/components/FeatureBadge", () => ({
  FeatureBadge: () => null,
}));

// ThemePreview embeds a real Monaco editor; stub it so the heavy codingame
// monaco runtime (which imports .css) isn't loaded in the node test env.
vi.mock("@/components/monaco/MonacoEditor", () => ({
  MonacoEditor: ({ content }: { content: string }) => (
    <textarea data-testid="monaco-editor" readOnly value={content} />
  ),
}));

// The editor-theme enumeration dynamic-imports the codingame VSCode api +
// services; stub it so the test doesn't pull that chain into jsdom.
vi.mock("@/components/monaco/editorThemes", () => ({
  BUILTIN_EDITOR_THEMES: [{ id: "vs", label: "Light", type: "light" }],
  getAvailableEditorThemes: vi.fn(async () => [
    { id: "Visual Studio Light", label: "Light", type: "light" },
    { id: "Visual Studio Dark", label: "Dark", type: "dark" },
  ]),
}));

// ThemePreview embeds the real result grid (SQLResultViewProvider +
// VirtualDataTable). Those transitively pull in the SQL
// Editor store chain (src/stores/sqlEditor/editor.ts), which reads
// useAppStore.getState() at module-eval time — colliding with this file's
// hoisted app-store mock. Stub them like MonacoEditor: render-only shells with
// no store usage. The theme preview only needs them to mount.
vi.mock("@/modules/sql-editor/components/ResultView/context", () => ({
  SQLResultViewProvider: ({ children }: { children: React.ReactNode }) => (
    <>{children}</>
  ),
}));
vi.mock("@/modules/sql-editor/components/ResultView/VirtualDataTable", () => ({
  VirtualDataTable: () => <div data-testid="virtual-data-table" />,
}));

vi.mock("@/components/PermissionGuard", () => ({
  PermissionGuard: ({ children }: { children: React.ReactNode }) => (
    <>{children}</>
  ),
}));

// The theme preview/editor import SQLEditorThemeScope etc.; render them as-is.

const storeState = {
  getWorkspaceProfile: () => mocks.profile,
  getPolicyByParentAndType:()=>({policy:{case:"queryDataPolicy"}}),
  getQueryDataPolicyByParent: () => mocks.policy,
  getOrFetchPolicyByParentAndType: mocks.getOrFetchPolicyByParentAndType,
  updateWorkspaceProfile: mocks.updateWorkspaceProfile,
  upsertPolicy: mocks.upsertPolicy,
};

vi.mock("@/stores/app", () => ({
  useAppStore: Object.assign(
    (selector: (s: typeof storeState) => unknown) => selector(storeState),
    { getState: () => storeState }
  ),
}));

vi.mock("@/stores", () => ({
  DEFAULT_MAX_RESULT_SIZE_IN_MB: 100,
}));

import { PRESET_BY_ID } from "@/modules/sql-editor/components/theme/presets";
import { hexToColor } from "@/utils/css";
import { SQLEditorSection } from "./SQLEditorSection";
import type { SectionHandle } from "./useSettingSection";

let container: HTMLDivElement;
let root: Root;

function render(el: ReactElement) {
  act(() => {
    root.render(el);
  });
}

beforeEach(() => {
  container = document.createElement("div");
  document.body.appendChild(container);
  root = createRoot(container);
  mocks.isSaaSMode = false;
  mocks.profile.sqlEditorThemeId = "";
  mocks.profile.sqlEditorCustomTheme = undefined;
  mocks.profile.sqlResultSize = 0n;
  mocks.profile.queryTimeout = undefined;
  mocks.policy.disableCopyData = false;
  mocks.policy.allowAdminDataSource = false;
  mocks.policy.maximumResultRows = 0n;
  mocks.updateWorkspaceProfile.mockClear();
  mocks.upsertPolicy.mockClear();
  mocks.hasWorkspacePermissionV2.mockReturnValue(true);
});

afterEach(() => {
  act(() => root.unmount());
  container.remove();
});

const CUSTOM = "settings.general.workspace.sql-editor-theme.custom";
const COLORS_AND_PREVIEW =
  "settings.general.workspace.sql-editor-theme.colors-and-preview";

const themeCard = (name: string) =>
  within(container).getByRole("radio", { name });

const detailsButton = (name: string) =>
  within(container).getByRole("button", { name });

const click = (element: HTMLElement) => act(() => element.click());

describe("SQLEditorSection theme", () => {
  test("selecting a preset sets dirty and saves the theme id, clearing custom", async () => {
    const ref = createRef<SectionHandle>();
    render(
      <SQLEditorSection ref={ref} title="SQL Editor" onDirtyChange={() => {}} />
    );

    expect(ref.current?.isDirty()).toBe(false);

    click(themeCard("Default Dark"));

    expect(ref.current?.isDirty()).toBe(true);

    await act(async () => {
      await ref.current?.update();
    });

    const themeCall = mocks.updateWorkspaceProfile.mock.calls.find((c) =>
      c[0].updateMask.paths.includes(
        "value.workspace_profile.sql_editor_theme_id"
      )
    );
    expect(themeCall).toBeTruthy();
    expect(themeCall![0].payload.sqlEditorThemeId).toBe("dark");
    expect(themeCall![0].payload.sqlEditorCustomTheme).toBeUndefined();
    expect(themeCall![0].updateMask.paths).toEqual([
      "value.workspace_profile.sql_editor_theme_id",
      "value.workspace_profile.sql_editor_custom_theme",
    ]);
  });

  test("saving a theme-only change does not upsert unchanged query policy", async () => {
    const ref = createRef<SectionHandle>();
    render(
      <SQLEditorSection ref={ref} title="SQL Editor" onDirtyChange={() => {}} />
    );

    click(themeCard("Default Dark"));

    await act(async () => {
      await ref.current?.update();
    });

    expect(mocks.upsertPolicy).not.toHaveBeenCalled();
  });

  test("selecting Custom + editing an anchor yields a full-token draft with stable uuid", async () => {
    const ref = createRef<SectionHandle>();
    render(
      <SQLEditorSection ref={ref} title="SQL Editor" onDirtyChange={() => {}} />
    );

    click(themeCard(CUSTOM));

    expect(ref.current?.isDirty()).toBe(true);

    // Capture the seeded uuid from the first save.
    await act(async () => {
      await ref.current?.update();
    });
    const firstCall = mocks.updateWorkspaceProfile.mock.calls.find(
      (c) => c[0].payload.sqlEditorCustomTheme
    );
    expect(firstCall).toBeTruthy();
    const draft = firstCall![0].payload.sqlEditorCustomTheme!;
    const id = draft.id;
    expect(id).toMatch(/[0-9a-f-]{36}/);
    // Tokens are complete (background present).
    expect(draft.tokens["--color-background"]).toMatchObject({
      red: 1,
      green: 1,
      blue: 1,
    });
    expect(draft.tokens["--color-main"]).toEqual(
      expect.objectContaining({
        red: expect.closeTo(11 / 255),
        green: expect.closeTo(17 / 255),
        blue: expect.closeTo(15 / 255),
      })
    );

    // Edit a color anchor; uuid must be preserved.
    const colorInput = container.querySelector(
      'input[type="color"]'
    ) as HTMLInputElement;
    expect(colorInput).toBeTruthy();
    act(() => {
      colorInput.value = "#123456";
      colorInput.dispatchEvent(new Event("input", { bubbles: true }));
    });

    mocks.updateWorkspaceProfile.mockClear();
    await act(async () => {
      await ref.current?.update();
    });
    const editedCall = mocks.updateWorkspaceProfile.mock.calls.find(
      (c) => c[0].payload.sqlEditorCustomTheme
    );
    expect(editedCall![0].payload.sqlEditorCustomTheme!.id).toBe(id);
  });

  test("revert restores the initial theme", () => {
    const ref = createRef<SectionHandle>();
    render(
      <SQLEditorSection ref={ref} title="SQL Editor" onDirtyChange={() => {}} />
    );

    click(themeCard("Default Dark"));
    expect(ref.current?.isDirty()).toBe(true);

    act(() => {
      ref.current?.revert();
    });
    expect(ref.current?.isDirty()).toBe(false);
  });

  test("defaults to Default Light when the workspace has no theme config", () => {
    // beforeEach leaves sqlEditorThemeId = "" (a brand-new workspace).
    const ref = createRef<SectionHandle>();
    render(
      <SQLEditorSection ref={ref} title="SQL Editor" onDirtyChange={() => {}} />
    );

    expect(themeCard("Default Light")).toBeChecked();
    // The default selection must not register as a pending change.
    expect(ref.current?.isDirty()).toBe(false);
  });

  test("without setWorkspaceProfile permission the theme control is disabled", () => {
    mocks.hasWorkspacePermissionV2.mockImplementation(
      (p: string) => p !== "bb.settings.setWorkspaceProfile"
    );
    const ref = createRef<SectionHandle>();
    render(
      <SQLEditorSection ref={ref} title="SQL Editor" onDirtyChange={() => {}} />
    );

    for (const card of within(container).getAllByRole("radio")) {
      expect(card).toHaveAttribute("aria-disabled", "true");
    }
  });

  test("the preview of a built-in theme stays hidden until requested", () => {
    render(<SQLEditorSection title="SQL Editor" onDirtyChange={() => {}} />);
    const preview = () => within(container).queryByTestId("monaco-editor");

    click(themeCard("Default Dark"));
    expect(preview()).toBeNull();

    click(detailsButton("common.preview"));
    expect(preview()).toBeInTheDocument();
    click(themeCard("Solarized Dark"));
    expect(preview()).toBeInTheDocument();

    click(detailsButton("common.preview"));
    expect(preview()).toBeNull();
  });

  test("selecting Custom opens the colors and leaving it closes them", () => {
    const ref = createRef<SectionHandle>();
    render(
      <SQLEditorSection ref={ref} title="SQL Editor" onDirtyChange={() => {}} />
    );
    const colors = () => container.querySelector('input[type="color"]');

    click(themeCard(CUSTOM));
    expect(colors()).toBeInTheDocument();
    expect(detailsButton(COLORS_AND_PREVIEW)).toHaveAttribute(
      "aria-expanded",
      "true"
    );

    click(themeCard("Default Dark"));
    expect(colors()).toBeNull();
    expect(detailsButton("common.preview")).toHaveAttribute(
      "aria-expanded",
      "false"
    );

    click(themeCard(CUSTOM));
    act(() => ref.current?.revert());
    expect(colors()).toBeNull();
    expect(themeCard("Default Light")).toBeChecked();
  });

  const saveDarkCustomTheme = (monacoBase: string) => {
    mocks.profile.sqlEditorThemeId = "custom-id";
    mocks.profile.sqlEditorCustomTheme = {
      id: "custom-id",
      name: "Custom",
      monacoBase,
      tokens: Object.fromEntries(
        Object.entries(PRESET_BY_ID.dark.tokens).map(([key, hex]) => [
          key,
          hexToColor(hex),
        ])
      ),
    };
  };

  test.each([
    { preset: "light", keyword: "#0000ff" },
    { preset: "dark", keyword: "#569cd6" },
  ])("the Custom card shows its $preset syntax colors on a dark background", async ({
    preset,
    keyword,
  }) => {
    saveDarkCustomTheme(PRESET_BY_ID[preset].monacoBase);
    await act(async () => {
      root.render(
        <SQLEditorSection title="SQL Editor" onDirtyChange={() => {}} />
      );
    });

    const card = themeCard(CUSTOM).closest("label")!;
    expect(within(card).getByText("SELECT")).toHaveStyle({ color: keyword });
  });

  test("a saved custom theme starts with its colors closed", () => {
    saveDarkCustomTheme(PRESET_BY_ID.dark.monacoBase);
    render(<SQLEditorSection title="SQL Editor" onDirtyChange={() => {}} />);

    expect(themeCard(CUSTOM)).toBeChecked();
    expect(container.querySelector('input[type="color"]')).toBeNull();

    click(detailsButton(COLORS_AND_PREVIEW));
    expect(container.querySelector('input[type="color"]')).toBeInTheDocument();
  });
});

describe("SQLEditorSection query data policy toggles", () => {
  beforeEach(() => {
    mocks.policy.disableDownload = false;
  });

  function settingSwitch(name: string) {
    return within(container).getByRole("switch", { name });
  }

  const ALLOW_DOWNLOAD = "settings.general.workspace.allow-download.self";

  test("names each policy independently of its help text and feature badge", () => {
    render(<SQLEditorSection title="SQL Editor" onDirtyChange={() => {}} />);
    const download = settingSwitch(ALLOW_DOWNLOAD);
    expect(download).toHaveAccessibleDescription(
      "settings.general.workspace.allow-download.description"
    );
    expect(settingSwitch("settings.general.workspace.data-copy")).not.toHaveAccessibleDescription();
    expect(settingSwitch("settings.general.workspace.allow-admin-data-source.self")).toHaveAccessibleDescription(
      "settings.general.workspace.allow-admin-data-source.description"
    );
    const before = download.getAttribute("aria-checked");
    act(() => {
      within(container).getByText(ALLOW_DOWNLOAD).click();
    });
    expect(download.getAttribute("aria-checked")).not.toBe(before);
    expect(download).toHaveAccessibleName(ALLOW_DOWNLOAD);
  });

  test("saving a toggle change upserts the remaining policy fields", async () => {
    const ref = createRef<SectionHandle>();
    render(
      <SQLEditorSection ref={ref} title="SQL Editor" onDirtyChange={() => {}} />
    );
    act(() => {
      settingSwitch("settings.general.workspace.data-copy").click();
    });
    expect(ref.current?.isDirty()).toBe(true);

    const saved=vi.fn();
    await act(async () => {
      await ref.current?.update(saved);
    });

    expect(saved).toHaveBeenCalledExactlyOnceWith("settings.general.workspace.data-copy");
    expect(mocks.upsertPolicy).toHaveBeenCalledTimes(1);
    expect(mocks.upsertPolicy.mock.calls[0][0]).toMatchObject({
      policy: {
        policy: {
          case: "queryDataPolicy",
          value: {
            disableCopyData: true,
            disableDownload: false,
            allowAdminDataSource: false,
          },
        },
      },
    });
  });

  test("allows download by default", () => {
    render(<SQLEditorSection title="SQL Editor" onDirtyChange={() => {}} />);

    expect(settingSwitch(ALLOW_DOWNLOAD)).toHaveAttribute(
      "aria-checked",
      "true"
    );
  });

  test("turning off download saves disable_download", async () => {
    const ref = createRef<SectionHandle>();
    render(
      <SQLEditorSection ref={ref} title="SQL Editor" onDirtyChange={() => {}} />
    );
    act(() => {
      settingSwitch(ALLOW_DOWNLOAD).click();
    });
    expect(settingSwitch(ALLOW_DOWNLOAD)).toHaveAttribute(
      "aria-checked",
      "false"
    );
    expect(ref.current?.isDirty()).toBe(true);

    await act(async () => {
      await ref.current?.update();
    });

    expect(mocks.upsertPolicy.mock.calls[0][0]).toMatchObject({
      policy: {
        policy: {
          value: { disableDownload: true },
        },
      },
    });
  });

  test("reads the stored setting", () => {
    mocks.policy.disableDownload = true;
    const ref = createRef<SectionHandle>();
    render(
      <SQLEditorSection ref={ref} title="SQL Editor" onDirtyChange={() => {}} />
    );

    expect(settingSwitch(ALLOW_DOWNLOAD)).toHaveAttribute(
      "aria-checked",
      "false"
    );
    expect(ref.current?.isDirty()).toBe(false);
  });
});

describe("SQLEditorSection maximum result size", () => {
  const RESULT_SIZE = "settings.general.workspace.maximum-sql-result.size.self";
  const RESULT_ROWS = "settings.general.workspace.maximum-sql-result.rows.self";

  test("shows the size and rows limits when self-hosted", () => {
    render(<SQLEditorSection title="SQL Editor" onDirtyChange={() => {}} />);

    expect(within(container).getByText(RESULT_SIZE)).toBeInTheDocument();
    expect(within(container).getByText(RESULT_ROWS)).toBeInTheDocument();
  });

  test("hides only the size limit on Cloud", () => {
    mocks.isSaaSMode = true;
    render(<SQLEditorSection title="SQL Editor" onDirtyChange={() => {}} />);

    expect(within(container).queryByText(RESULT_SIZE)).not.toBeInTheDocument();
    expect(within(container).getByText(RESULT_ROWS)).toBeInTheDocument();
  });
});
