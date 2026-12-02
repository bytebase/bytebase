import { create } from "@bufbuild/protobuf";
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import {
  type CatalogTagSetting,
  CatalogTagSettingSchema,
} from "@/types/proto-es/v1/setting_service_pb";

const mocks = vi.hoisted(() => ({
  setting: undefined as unknown as CatalogTagSetting,
  hasFeature: true,
  canSet: true,
  upsertSetting: vi.fn(),
  validateDraft: vi.fn(),
  validateForSave: vi.fn(),
  recordHandoff: vi.fn(),
  agent: {
    currentChatId: "chat-1",
    chats: [
      { id: "chat-1", archived: false, workspaceName: "workspaces/default" },
    ],
  },
}));

vi.mock("react-i18next", () => ({
  useTranslation: () => ({
    t: (key: string, options?: Record<string, unknown>) =>
      options
        ? `${key} ${Object.values(options).map(String).join(" ")}`
        : key,
  }),
}));
vi.mock("@/components/FeatureAttention", () => ({
  FeatureAttention: () => null,
}));
vi.mock("@/modules/agent/components/AgentPageHelpButton", () => ({
  AgentPageHelpButton: () => null,
}));
vi.mock("@/hooks/useUnsavedChangesGuard", () => ({
  useUnsavedChangesGuard: () => {},
}));
vi.mock("@/hooks/useCatalogTags", () => ({
  useCatalogTags: () => ({
    loaded: true,
    setting: mocks.setting,
    semanticTypes: mocks.setting.semanticTypes,
    levels: mocks.setting.levels,
    customTags: mocks.setting.customTags,
  }),
}));
vi.mock("@/stores", () => ({ pushNotification: vi.fn() }));
vi.mock("@/modules/agent/logic/semanticTypeDraft", () => ({
  validateSemanticTypeDraft: mocks.validateDraft,
  validateSemanticTypeDraftForSave: mocks.validateForSave,
}));
vi.mock("@/modules/agent/store/agent", () => ({
  useAgentStore: {
    getState: () => ({
      ...mocks.agent,
      recordSemanticTypeDraftHandoff: mocks.recordHandoff,
    }),
  },
}));
vi.mock("@/utils", () => ({
  hasWorkspacePermissionV2: (permission: string) =>
    permission === "bb.settings.set" && mocks.canSet,
}));
vi.mock("@/stores/app", () => {
  const state = () => ({
    hasFeature: () => mocks.hasFeature,
    upsertSetting: mocks.upsertSetting,
    workspaceResourceName: () => "workspaces/default",
    currentUser: { name: "users/member@example.com" },
  });
  return {
    useAppStore: Object.assign(
      (selector: (s: ReturnType<typeof state>) => unknown) => selector(state()),
      { getState: state }
    ),
  };
});

import {
  getSemanticTypeDraftEditorSnapshot,
  isSemanticTypeDraftTargetReady,
  openSemanticTypeDraftInEditor,
} from "@/modules/agent/logic/semanticTypeDraftTarget";
import { CatalogTagsPage } from "./CatalogTagsPage";

const agentContext = {
  workspaceName: "workspaces/default",
  userName: "users/member@example.com",
  chatId: "chat-1",
};
const agentDraft = {
  id: "6f1d2c3b-4a5e-4f60-8a7b-9c0d1e2f3a4b",
  title: "Passport",
  description: "Passport number",
};
const action = { messageId: "message-1", draftId: "draft-1" };

const sentSetting = (): CatalogTagSetting =>
  mocks.upsertSetting.mock.calls.at(-1)?.[0].value.value.value;

beforeEach(() => {
  mocks.setting = create(CatalogTagSettingSchema, {
    semanticTypes: [
      { id: "bb.email", title: "Email", icon: "📧" },
      { id: "employee_id", title: "Employee ID" },
    ],
    levels: [
      { level: 1, title: "Public" },
      { level: 2, title: "Internal" },
    ],
    customTags: [
      {
        key: "classification",
        title: "Classification",
        allowedValues: ["Contact"],
      },
    ],
  });
  mocks.hasFeature = true;
  mocks.canSet = true;
  mocks.upsertSetting.mockReset();
  mocks.upsertSetting.mockResolvedValue({});
  mocks.validateDraft.mockReset().mockImplementation(async (draft) => draft);
  mocks.validateForSave.mockReset().mockImplementation(async (draft) => ({
    draft,
    catalogTags: mocks.setting,
  }));
  mocks.recordHandoff.mockReset();
});

afterEach(cleanup);

describe("CatalogTagsPage", () => {
  test("keeps built-in semantic types read-only", () => {
    render(<CatalogTagsPage />);
    const builtin = screen.getByText("bb.email").closest("tr")!;
    expect(
      within(builtin).getByText("settings.catalog-tags.built-in")
    ).toBeInTheDocument();
    expect(within(builtin).queryByRole("button")).not.toBeInTheDocument();
    const custom = screen.getByText("employee_id").closest("tr")!;
    expect(
      within(custom).getByRole("button", {
        name: "settings.catalog-tags.edit-item Employee ID",
      })
    ).toBeInTheDocument();
  });

  test.each([
    ["without the feature", false, true],
    ["without bb.settings.set", true, false],
  ])("is read-only %s", (_, hasFeature, canSet) => {
    mocks.hasFeature = hasFeature;
    mocks.canSet = canSet;
    render(<CatalogTagsPage />);
    expect(screen.queryAllByRole("button")).toHaveLength(0);
    expect(screen.queryAllByRole("textbox")).toHaveLength(0);
    expect(screen.getByText("Internal")).toBeInTheDocument();
  });

  test("validates a new semantic type and saves the custom types", async () => {
    render(<CatalogTagsPage />);
    fireEvent.click(
      screen.getByRole("button", {
        name: "settings.catalog-tags.semantic-types.add",
      })
    );
    const id = await screen.findByLabelText("common.id");
    const title = screen.getByLabelText(
      "settings.sensitive-data.semantic-types.table.title"
    );
    const createButton = screen.getByRole("button", { name: "common.create" });

    fireEvent.change(id, { target: { value: "bb.mine" } });
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    fireEvent.blur(id);
    expect(id).toHaveAccessibleDescription(
      "settings.catalog-tags.error.id-reserved"
    );
    expect(
      screen.queryByText(
        "settings.sensitive-data.semantic-types.error.title-required"
      )
    ).not.toBeInTheDocument();
    fireEvent.change(id, { target: { value: "employee_id" } });
    expect(
      screen.getByText("settings.catalog-tags.error.id-duplicate")
    ).toBeInTheDocument();
    fireEvent.change(id, { target: { value: "badge_number" } });
    expect(createButton).toBeDisabled();
    fireEvent.change(title, { target: { value: "Badge number" } });
    expect(createButton).toBeEnabled();

    fireEvent.click(createButton);
    await waitFor(() => expect(mocks.upsertSetting).toHaveBeenCalledOnce());
    const sent = sentSetting();
    expect(sent.semanticTypes.map(({ id }) => id)).toEqual([
      "employee_id",
      "badge_number",
    ]);
    expect(sent.levels.map(({ level }) => level)).toEqual([1, 2]);
    expect(sent.customTags.map(({ key }) => key)).toEqual(["classification"]);
  });

  test("adds levels and removes only the last one", async () => {
    render(<CatalogTagsPage />);
    expect(
      screen.queryByRole("button", { name: "common.save" })
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", {
        name: "settings.catalog-tags.levels.remove 1",
      })
    ).not.toBeInTheDocument();

    fireEvent.click(
      screen.getByRole("button", { name: "settings.catalog-tags.levels.add" })
    );
    const third = screen.getByLabelText("settings.catalog-tags.levels.title-of 3");
    expect(third).toHaveValue("settings.catalog-tags.levels.default-title 3");
    expect(
      screen.queryByRole("button", {
        name: "settings.catalog-tags.levels.remove 2",
      })
    ).not.toBeInTheDocument();

    fireEvent.change(third, { target: { value: " " } });
    expect(screen.getByRole("button", { name: "common.save" })).toBeDisabled();
    expect(third).toHaveAccessibleDescription(
      "settings.sensitive-data.semantic-types.error.title-required"
    );
    fireEvent.change(third, { target: { value: "Confidential" } });
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "common.save" }));
    await waitFor(() => expect(mocks.upsertSetting).toHaveBeenCalledOnce());
    expect(
      sentSetting().levels.map(({ level, title }) => [level, title])
    ).toEqual([
      [1, "Public"],
      [2, "Internal"],
      [3, "Confidential"],
    ]);
  });

  test("disables level edits while the levels save", async () => {
    let finish = () => {};
    mocks.upsertSetting.mockReturnValue(
      new Promise<void>((resolve) => {
        finish = resolve;
      })
    );
    render(<CatalogTagsPage />);
    fireEvent.click(
      screen.getByRole("button", { name: "settings.catalog-tags.levels.add" })
    );
    fireEvent.click(screen.getByRole("button", { name: "common.save" }));
    expect(
      screen.getByRole("button", {
        name: "settings.catalog-tags.levels.remove 3",
      })
    ).toBeDisabled();
    finish();
    await waitFor(() =>
      expect(
        screen.queryByRole("button", { name: "common.save" })
      ).not.toBeInTheDocument()
    );
  });

  test("reverts a removed level", () => {
    render(<CatalogTagsPage />);
    fireEvent.click(
      screen.getByRole("button", {
        name: "settings.catalog-tags.levels.remove 2",
      })
    );
    expect(
      screen.queryByLabelText("settings.catalog-tags.levels.title-of 2")
    ).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "common.revert" }));
    expect(
      screen.getByLabelText("settings.catalog-tags.levels.title-of 2")
    ).toHaveValue("Internal");
  });

  test("validates a custom tag before saving it", async () => {
    render(<CatalogTagsPage />);
    fireEvent.click(
      screen.getByRole("button", {
        name: "settings.catalog-tags.custom-tags.add",
      })
    );
    const key = await screen.findByLabelText("common.key");
    fireEvent.change(key, { target: { value: "cost.center" } });
    fireEvent.blur(key);
    expect(key).toHaveAccessibleDescription(
      "settings.catalog-tags.error.key-invalid"
    );
    fireEvent.change(key, { target: { value: "domain" } });
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();

    const values = screen.getByLabelText(
      "settings.catalog-tags.custom-tags.allowed-values"
    );
    fireEvent.blur(values);
    expect(values).toHaveAccessibleDescription(
      "settings.catalog-tags.error.values-required"
    );
    fireEvent.change(values, { target: { value: "HR" } });
    fireEvent.keyDown(values, { key: "Enter" });
    fireEvent.click(screen.getByRole("button", { name: "common.create" }));

    await waitFor(() => expect(mocks.upsertSetting).toHaveBeenCalledOnce());
    expect(sentSetting().customTags.at(-1)).toMatchObject({
      key: "domain",
      allowedValues: ["HR"],
    });
  });

  test("keeps the delete dialog open with the server error", async () => {
    mocks.upsertSetting.mockRejectedValue(
      new Error('semantic type "employee_id" is in use')
    );
    render(<CatalogTagsPage />);
    fireEvent.click(
      screen.getByRole("button", {
        name: "settings.catalog-tags.delete-item Employee ID",
      })
    );
    fireEvent.click(
      await screen.findByRole("button", { name: "common.delete" })
    );
    expect(
      await screen.findByText('semantic type "employee_id" is in use')
    ).toBeInTheDocument();
    expect(sentSetting().semanticTypes).toHaveLength(0);
    expect(
      screen.getByRole("button", { name: "common.delete" })
    ).toBeInTheDocument();
  });

  test("registers an Agent draft target only for editors", async () => {
    render(<CatalogTagsPage />);
    expect(isSemanticTypeDraftTargetReady(agentContext)).toBe(true);
    cleanup();
    mocks.canSet = false;
    render(<CatalogTagsPage />);
    expect(isSemanticTypeDraftTargetReady(agentContext)).toBe(false);
  });

  test("opens an Agent draft for review and records it created after saving", async () => {
    render(<CatalogTagsPage />);
    const snapshot = await getSemanticTypeDraftEditorSnapshot(agentContext);
    expect(snapshot?.busy).toBe(false);

    await openSemanticTypeDraftInEditor(agentDraft, agentContext, action, snapshot);

    const id = await screen.findByDisplayValue(agentDraft.id);
    expect(id).toBeDisabled();
    expect(screen.getByDisplayValue("Passport")).toBeInTheDocument();
    expect(mocks.upsertSetting).not.toHaveBeenCalled();
    expect(
      (await getSemanticTypeDraftEditorSnapshot(agentContext))?.busy
    ).toBe(true);

    fireEvent.click(screen.getByRole("button", { name: "common.create" }));
    await waitFor(() => expect(mocks.upsertSetting).toHaveBeenCalled());
    expect(mocks.validateForSave).toHaveBeenCalledWith(
      agentDraft,
      agentContext
    );
    expect(sentSetting().semanticTypes.map(({ id }) => id)).toEqual([
      "employee_id",
      agentDraft.id,
    ]);
    expect(mocks.recordHandoff).toHaveBeenCalledWith(
      "chat-1",
      "message-1",
      "draft-1",
      "created"
    );
  });

  test("saves an Agent draft onto the setting it was validated against", async () => {
    const fresh = create(CatalogTagSettingSchema, {
      semanticTypes: [{ id: "employee_id", title: "Employee ID" }],
      levels: [{ level: 1, title: "Restricted" }],
      customTags: [],
    });
    mocks.validateForSave.mockImplementation(async (draft) => ({
      draft,
      catalogTags: fresh,
    }));
    render(<CatalogTagsPage />);
    await openSemanticTypeDraftInEditor(agentDraft, agentContext, action);
    await screen.findByDisplayValue(agentDraft.id);

    fireEvent.click(screen.getByRole("button", { name: "common.create" }));
    await waitFor(() => expect(mocks.upsertSetting).toHaveBeenCalled());
    const sent = sentSetting();
    expect(sent.levels.map(({ title }) => title)).toEqual(["Restricted"]);
    expect(sent.customTags).toEqual([]);
    expect(sent.semanticTypes.map(({ id }) => id)).toEqual([
      "employee_id",
      agentDraft.id,
    ]);
  });

  test("keeps an Agent draft open when its save validation fails", async () => {
    mocks.validateForSave.mockRejectedValue(new Error("stale"));
    render(<CatalogTagsPage />);
    await openSemanticTypeDraftInEditor(agentDraft, agentContext, action);
    await screen.findByDisplayValue(agentDraft.id);

    fireEvent.click(screen.getByRole("button", { name: "common.create" }));

    expect(
      await screen.findByText("agent.semantic-type-draft.save-failed")
    ).toBeInTheDocument();
    expect(mocks.upsertSetting).not.toHaveBeenCalled();
    expect(mocks.recordHandoff).not.toHaveBeenCalled();
  });

  test("rejects an Agent draft while another edit is open", async () => {
    render(<CatalogTagsPage />);
    fireEvent.click(
      screen.getByRole("button", {
        name: "settings.catalog-tags.semantic-types.add",
      })
    );
    await expect(
      openSemanticTypeDraftInEditor(agentDraft, agentContext, action)
    ).rejects.toThrow();
    expect(mocks.validateDraft).not.toHaveBeenCalled();
  });
});
