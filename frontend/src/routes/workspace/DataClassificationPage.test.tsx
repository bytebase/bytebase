import { Code, ConnectError } from "@connectrpc/connect";
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const { state, guard, editor } = vi.hoisted(() => ({
  guard: vi.fn(),
  editor: {
    onDidChangeModelContent: vi.fn<(callback: () => void) => void>(),
    getValue: vi.fn<() => string>(),
    setValue: vi.fn(),
    updateOptions: vi.fn(),
    focus: vi.fn(),
    dispose: vi.fn(),
  },
  state: {
    classification: () => [
      {
        id: "classification-config",
        title: "Data classification",
        levels: [{ title: "Confidential", level: 1 }],
        classification: {
          confidential: { id: "confidential", title: "Confidential", level: 1 },
        },
      },
    ],
    getOrFetchSettingByName: vi.fn(async () => undefined),
    hasFeature: vi.fn(() => true),
    settingsByName: {},
    upsertSetting: vi.fn(async (_request: unknown) => undefined),
  },
}));

vi.mock("@/stores/app", () => ({
  useAppStore: Object.assign(
    (selector: (store: typeof state) => unknown) => selector(state),
    { getState: () => state }
  ),
}));

vi.mock("@/stores", () => ({ pushNotification: vi.fn() }));
vi.mock("@/hooks/useUnsavedChangesGuard", () => ({
  useUnsavedChangesGuard: guard,
}));
vi.mock("@/components/monaco/core", () => ({
  createMonacoEditor: ({ options }: { options: { value: string } }) => {
    editor.getValue.mockReturnValue(options.value);
    return editor;
  },
}));
vi.mock("@/utils", () => ({ hasWorkspacePermissionV2: () => true }));
vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));
vi.mock("@/components/ClassificationTree", () => ({
  ClassificationTree: () => null,
}));
vi.mock("@/components/FeatureAttention", () => ({
  FeatureAttention: () => null,
}));
vi.mock("@/modules/agent/components/AgentPageHelpButton", () => ({
  AgentPageHelpButton: () => <button type="button">Ask Agent</button>,
}));

import { pushNotification } from "@/stores";
import { Setting_SettingName } from "@/types/proto-es/v1/setting_service_pb";
import { DataClassificationPage } from "./DataClassificationPage";

beforeEach(() => {
  vi.clearAllMocks();
  state.hasFeature.mockReturnValue(true);
});

afterEach(cleanup);

async function openClearConfirmation() {
  render(<DataClassificationPage />);
  const trigger = await screen.findByRole("button", { name: "common.clear" });
  fireEvent.click(trigger);
  return { trigger, dialog: await screen.findByRole("dialog") };
}

const draft = JSON.stringify({
  ...state.classification()[0],
  title: "Revised classification",
});

async function edit(content: string) {
  render(<DataClassificationPage />);
  fireEvent.click(await screen.findByRole("button", { name: "common.edit" }));
  await waitFor(() =>
    expect(editor.onDidChangeModelContent).toHaveBeenCalled()
  );
  const change = (text: string) => {
    editor.getValue.mockReturnValue(text);
    act(() => editor.onDidChangeModelContent.mock.calls[0][0]());
  };
  expect(guard).toHaveBeenLastCalledWith(false);
  change(content);
  expect(guard).toHaveBeenLastCalledWith(true);
  return { change, save: screen.getByRole("button", { name: "common.save" }) };
}

describe("DataClassificationPage", () => {
  it.each([
    ["{", "invalid-json"],
    ["null", "missing-classification"],
    ['{"classification":{}}', "empty-classification"],
    ['{"classification":{"a":{}}}', "missing-levels"],
    [
      '{"classification":{"a":{"id":"a"}},"levels":[{"level":1},{"level":1}]}',
      "invalid-levels",
    ],
    [
      '{"classification":{"a":null},"levels":[{"level":1}]}',
      "invalid-category",
    ],
    [
      '{"classification":{"a":{"id":"a","level":2}},"levels":[{"level":1}]}',
      "invalid-category",
    ],
    [
      '{"classification":{"a":{"id":"a"},"b":{"id":"a"}},"levels":[{"level":1}]}',
      "invalid-category",
    ],
    [
      '{"classification":{"a":{"id":"a","title":42}},"levels":[{"level":1}]}',
      "invalid-title",
    ],
  ])("identifies invalid drafts in the editor: %s", async (value, key) => {
    const { change, save } = await edit(value);
    fireEvent.click(save);
    expect(screen.getByRole("alert")).toHaveTextContent(
      `settings.sensitive-data.classification.${key}`
    );
    expect(
      screen.getByRole("group", {
        name: "settings.sidebar.data-classification",
      })
    ).toHaveAttribute("aria-describedby", "classification-error");
    expect(editor.focus).toHaveBeenCalledOnce();
    expect(pushNotification).not.toHaveBeenCalled();
    expect(state.upsertSetting).not.toHaveBeenCalled();
    change(draft);
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("releases the navigation guard and clears validation on revert or cancel", async () => {
    const { save, change } = await edit("null");
    fireEvent.click(save);
    fireEvent.click(screen.getByRole("button", { name: "common.revert" }));
    expect(guard).toHaveBeenLastCalledWith(false);
    expect(screen.queryByRole("alert")).toBeNull();
    change(draft);
    fireEvent.click(screen.getByRole("button", { name: "common.cancel" }));
    expect(guard).toHaveBeenLastCalledWith(false);
    expect(state.upsertSetting).not.toHaveBeenCalled();
  });

  it("locks the editor and actions until one save completes", async () => {
    let finish!: () => void;
    state.upsertSetting.mockReturnValueOnce(
      new Promise<undefined>((resolve) => {
        finish = () => resolve(undefined);
      })
    );
    const { save } = await edit(draft);
    fireEvent.click(save);
    expect(save).toBeDisabled();
    expect(
      screen.getByRole("button", { name: "common.revert" })
    ).toBeDisabled();
    expect(
      screen.getByRole("button", { name: "common.cancel" })
    ).toBeDisabled();
    expect(editor.updateOptions).toHaveBeenLastCalledWith({ readOnly: true });
    fireEvent.click(save);
    expect(state.upsertSetting).toHaveBeenCalledOnce();
    expect(state.upsertSetting.mock.calls[0][0]).toMatchObject({
      value: {
        value: {
          case: "dataClassification",
          value: { configs: [JSON.parse(draft)] },
        },
      },
    });
    expect(guard).toHaveBeenLastCalledWith(true);
    finish();
    await screen.findByRole("button", { name: "common.edit" });
    expect(guard).toHaveBeenLastCalledWith(false);
  });

  it.each([
    [Code.InvalidArgument, "failed-to-update-setting"],
    [Code.Unavailable, "save-unconfirmed"],
  ] as const)(
    "preserves a failed draft for manual retry (%s)",
    async (code, message) => {
      state.upsertSetting.mockRejectedValueOnce(
        new ConnectError("rejected", code)
      );
      const { save } = await edit(draft);
      fireEvent.click(save);
      expect(await screen.findByRole("alert")).toHaveTextContent(message);
      expect(pushNotification).not.toHaveBeenCalled();
      expect(editor.getValue()).toBe(draft);
      expect(guard).toHaveBeenLastCalledWith(true);
      expect(save).toBeEnabled();
      fireEvent.click(save);
      await screen.findByRole("button", { name: "common.edit" });
      expect(screen.queryByRole("alert")).toBeNull();
      expect(state.upsertSetting).toHaveBeenCalledTimes(2);
    }
  );

  it("lets the toolbar actions wrap within the available width", async () => {
    render(<DataClassificationPage />);
    const helpButton = await screen.findByRole("button", {
      name: "Ask Agent",
    });
    const group = helpButton.parentElement;

    expect(group?.classList.contains("flex-wrap")).toBe(true);
    expect(group?.classList.contains("gap-2")).toBe(true);
    expect(group?.classList.contains("min-w-0")).toBe(true);
    expect(group?.classList.contains("max-w-full")).toBe(true);
    expect(group?.classList.contains("shrink-0")).toBe(false);
  });

  it("opens Clear confirmation outside the toolbar without replacing its trigger", async () => {
    const { trigger, dialog } = await openClearConfirmation();
    const toolbar = trigger.closest("[data-slot='workspace-page-toolbar']");

    expect(trigger).toHaveClass("h-8", "px-3");
    expect(trigger.querySelector("svg")).toHaveClass("size-4", "mr-1");
    expect(toolbar).toContainElement(trigger);
    expect(toolbar).not.toContainElement(dialog);
    expect(
      within(toolbar as HTMLElement).getByRole("button", {
        name: "common.clear",
      })
    ).toBe(trigger);
    expect(
      within(toolbar as HTMLElement).getByRole("button", {
        name: "common.edit",
      })
    ).toBeVisible();
    expect(
      within(dialog).getByText(
        "settings.sensitive-data.classification.clear-title"
      )
    ).toBeVisible();
    expect(state.upsertSetting).not.toHaveBeenCalled();
  });

  it("cancels Clear without changing the saved configuration", async () => {
    const { trigger, dialog } = await openClearConfirmation();

    fireEvent.click(
      within(dialog).getByRole("button", { name: "common.cancel" })
    );

    await waitFor(() =>
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument()
    );
    expect(trigger).toBeVisible();
    expect(state.upsertSetting).not.toHaveBeenCalled();
  });

  it("clears the saved configuration only after confirmation", async () => {
    const { dialog } = await openClearConfirmation();

    fireEvent.click(
      within(dialog).getByRole("button", { name: "common.clear" })
    );

    await waitFor(() => expect(state.upsertSetting).toHaveBeenCalledOnce());
    expect(state.upsertSetting.mock.calls[0][0]).toMatchObject({
      name: Setting_SettingName.DATA_CLASSIFICATION,
      report: { byCaller: true },
      value: {
        value: { case: "dataClassification", value: { configs: [] } },
      },
    });
    await waitFor(() =>
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument()
    );
  });

  it("keeps Clear disabled when data classification is unavailable", async () => {
    state.hasFeature.mockReturnValue(false);
    render(<DataClassificationPage />);
    const trigger = await screen.findByRole("button", { name: "common.clear" });

    expect(trigger).toBeDisabled();
    fireEvent.click(trigger);

    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(state.upsertSetting).not.toHaveBeenCalled();
  });
});
