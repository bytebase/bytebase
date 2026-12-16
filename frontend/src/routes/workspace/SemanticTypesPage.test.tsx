import type { ReactNode } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import {
  lazyExtractDomRefSuggestions,
  lazyExtractDomTree,
} from "@/modules/agent/dom";
import { SemanticTypesPage } from "./SemanticTypesPage";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  getOrFetchSettingByName: vi.fn(async () => undefined),
  getSettingByName: vi.fn<() => unknown>(() => undefined),
  upsertSetting: vi.fn(async (_request: unknown): Promise<void> => undefined),
  pushNotification: vi.fn(),
  notify: vi.fn(),
  useUnsavedChangesGuard: vi.fn(),
  getSetting: vi.fn(async () => undefined as unknown),
  setSettingByName: vi.fn(),
  validateDraft: vi.fn(async (draft: unknown, _context: unknown) => draft),
  validateDraftForSave: vi.fn(
    async (draft: unknown, _context: unknown) => ({
      draft,
      types: [] as Array<{ id: string }>,
    })
  ),
  recordHandoff: vi.fn(),
  hasPermission: true,
  hasFeature: true,
  userName: "users/member@example.com",
  workspaceName: "workspaces/test",
  currentChatId: "chat-test",
  chats: [
    { id: "chat-test", workspaceName: "workspaces/test", archived: false },
  ],
  target: undefined as
    | {
        getSnapshot: () => Promise<
          { sessionId: string; revision: string; busy: boolean } | undefined
        >;
        open: (
          draft: unknown,
          chatId: string,
          origin?: unknown
        ) => Promise<void>;
      }
    | undefined,
}));

vi.mock("@/api", () => ({
  settingServiceClientConnect: { getSetting: mocks.getSetting },
}));

vi.mock("@/stores", () => ({ pushNotification: mocks.pushNotification }));

vi.mock("@/modules/agent/components/AgentPageHelpButton", () => ({
  AgentPageHelpButton: () => <button type="button">Ask Agent</button>,
}));

vi.mock("@/modules/agent/store/agent", () => ({
  useAgentStore: {
    getState: () => ({
      recordSemanticTypeDraftHandoff: mocks.recordHandoff,
      currentChatId: mocks.currentChatId,
      chats: mocks.chats,
    }),
  },
}));

vi.mock("@/modules/agent/logic/semanticTypeDraft", () => ({
  validateSemanticTypeDraft: mocks.validateDraft,
  validateSemanticTypeDraftForSave: mocks.validateDraftForSave,
}));

vi.mock("@/modules/agent/logic/semanticTypeDraftTarget", () => ({
  registerSemanticTypeDraftTarget: (
    _context: unknown,
    target: NonNullable<typeof mocks.target>
  ) => {
    mocks.target = target;
    return () => {
      if (mocks.target === target) mocks.target = undefined;
    };
  },
}));

vi.mock("react-i18next", async (importOriginal) => ({
  ...(await importOriginal<typeof import("react-i18next")>()),
  useTranslation: () => ({ t: (key: string) => key }),
}));

vi.mock("@/components/FeatureAttention", () => ({
  FeatureAttention: () => null,
}));

vi.mock("@/hooks/useUnsavedChangesGuard", () => ({
  useUnsavedChangesGuard: mocks.useUnsavedChangesGuard,
}));

vi.mock("@/components/ui/tooltip", () => ({
  Tooltip: ({
    children,
    content,
    render,
  }: {
    children?: ReactNode;
    content: ReactNode;
    render?: ReactNode;
  }) => (
    <span
      data-tooltip-content={typeof content === "string" ? content : undefined}
    >
      {render ?? children}
    </span>
  ),
}));

vi.mock("@/components/WorkspacePageLayout", () => ({
  WorkspacePageInfo: ({ description }: { description: ReactNode }) => (
    <div>{description}</div>
  ),
  WorkspacePageLayout: ({ children }: { children: ReactNode }) => (
    <main>{children}</main>
  ),
  WorkspacePageToolbar: ({ children }: { children: ReactNode }) => (
    <div>{children}</div>
  ),
}));

vi.mock("@/stores/app", () => {
  type MockAppState = {
    getSettingByName: () => unknown;
    hasInstanceFeature: () => boolean;
    settingsByName: Map<unknown, unknown>;
    currentUser: { name: string };
    workspaceResourceName: () => string;
  };
  const state: MockAppState = {
    getSettingByName: mocks.getSettingByName,
    hasInstanceFeature: () => mocks.hasFeature,
    settingsByName: new Map(),
    get currentUser() {
      return { name: mocks.userName };
    },
    workspaceResourceName: () => mocks.workspaceName,
  };
  const useAppStore = Object.assign(
    (selector: (state: MockAppState) => unknown) => selector(state),
    {
      getState: () => ({
        ...state,
        getOrFetchSettingByName: mocks.getOrFetchSettingByName,
        getSettingByName: mocks.getSettingByName,
        upsertSetting: mocks.upsertSetting,
        setSettingByName: mocks.setSettingByName,
        notify: mocks.notify,
      }),
    }
  );
  return { useAppStore };
});

vi.mock("@/utils", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/utils")>()),
  hasWorkspacePermissionV2: () => mocks.hasPermission,
}));

const roots: Array<ReturnType<typeof createRoot>> = [];

beforeEach(() => {
  mocks.hasPermission = true;
  mocks.hasFeature = true;
  mocks.userName = "users/member@example.com";
  mocks.workspaceName = "workspaces/test";
  mocks.currentChatId = "chat-test";
  mocks.chats = [
    { id: "chat-test", workspaceName: "workspaces/test", archived: false },
  ];
  mocks.target = undefined;
  mocks.getSettingByName.mockReturnValue(undefined);
  mocks.getSetting.mockResolvedValue({
    value: { value: { case: "semanticType", value: { types: [] } } },
  });
  mocks.validateDraftForSave.mockImplementation(async (draft) => {
    const setting = (await mocks.getSetting()) as
      | {
          value: {
            value: { case: string; value: { types: Array<{ id: string }> } };
          };
        }
      | undefined;
    const value = setting?.value.value;
    if (value?.case !== "semanticType") throw new Error("Unavailable setting");
    if (value.value.types.some(({ id }) => id === (draft as { id: string }).id)) {
      throw new Error("Existing type ID");
    }
    return { draft, types: value.value.types };
  });
  mocks.validateDraft.mockImplementation(
    async (draft, context) =>
      (await mocks.validateDraftForSave(draft, context)).draft
  );
  mocks.upsertSetting.mockResolvedValue(undefined);
});

afterEach(() => {
  for (const root of roots.splice(0)) {
    act(() => root.unmount());
  }
  mocks.getOrFetchSettingByName.mockClear();
  mocks.getSettingByName.mockClear();
  mocks.upsertSetting.mockClear();
  mocks.pushNotification.mockClear();
  mocks.notify.mockClear();
  mocks.useUnsavedChangesGuard.mockClear();
  mocks.validateDraft.mockClear();
  mocks.validateDraftForSave.mockClear();
  mocks.getSetting.mockClear();
  mocks.setSettingByName.mockClear();
  mocks.recordHandoff.mockClear();
  vi.restoreAllMocks();
});

async function renderPage() {
  const container = document.createElement("div");
  const root = createRoot(container);
  roots.push(root);
  await act(async () => {
    root.render(<SemanticTypesPage />);
    await Promise.resolve();
  });
  return { container, root };
}

function draftFixture() {
  return {
    id: "329ea6d8-86f1-4c50-9541-c73b61403816",
    title: "Custom email",
    description: "Replacement masking",
    algorithm: {
      $typeName: "bytebase.v1.Algorithm",
      mask: {
        case: "fullMask",
        value: {
          $typeName: "bytebase.v1.Algorithm.FullMask",
          substitution: "hidden",
        },
      },
    },
  };
}

function originFixture() {
  return {
    workspaceName: mocks.workspaceName,
    userName: mocks.userName,
    chatId: "chat-test",
    messageId: "message-test",
    draftId: "draft-test",
  };
}

function changeInput(input: HTMLInputElement | null, value: string) {
  expect(input).not.toBeNull();
  Object.getOwnPropertyDescriptor(
    HTMLInputElement.prototype,
    "value"
  )?.set?.call(input, value);
  input?.dispatchEvent(new Event("input", { bubbles: true }));
}

function getSheetDialog() {
  return document.querySelector<HTMLElement>('[role="dialog"]');
}

function getSheetTitleInput() {
  return getSheetDialog()?.querySelector<HTMLInputElement>(
    'input[placeholder="settings.sensitive-data.semantic-types.title-placeholder"]'
  ) ?? null;
}

function getSheetSubmitButton() {
  return getSheetDialog()?.querySelector<HTMLButtonElement>(
    'button[type="submit"]'
  ) ?? null;
}

function getSheetCancelButton() {
  return (
    Array.from(
      getSheetDialog()?.querySelectorAll<HTMLButtonElement>("button") ?? []
    ).find((button) => button.textContent === "common.cancel") ?? null
  );
}

function getCreateButton(container: HTMLElement) {
  return (
    Array.from(container.querySelectorAll<HTMLButtonElement>("button")).find(
      (button) => button.textContent === "common.create"
    ) ?? null
  );
}

function getRowById(container: HTMLElement, id: string) {
  return (
    Array.from(container.querySelectorAll("tbody tr")).find(
      (row) => row.querySelector("code")?.textContent === id
    ) ?? null
  );
}

function getRowIds(container: HTMLElement) {
  return Array.from(container.querySelectorAll("tbody tr")).map(
    (row) => row.querySelector("code")?.textContent ?? null
  );
}

describe("SemanticTypesPage", () => {
  test("retains a semantic type until its confirmed deletion is persisted", async () => {
    mocks.getSettingByName.mockReturnValue({
      value: {
        value: {
          case: "semanticType",
          value: {
            types: [{ id: "custom-email", title: "Custom email" }],
          },
        },
      },
    });
    let finish!: () => void;
    mocks.upsertSetting.mockImplementationOnce(
      () =>
        new Promise<void>((resolve) => {
          finish = resolve;
        })
    );
    const { container } = await renderPage();
    const row = getRowById(container, "custom-email");
    const deleteTrigger = row?.querySelector<HTMLButtonElement>(
      'button[aria-label="common.delete"]'
    );
    expect(deleteTrigger).not.toBeNull();
    act(() => deleteTrigger?.click());
    await act(async () => {
      Array.from(document.querySelectorAll<HTMLButtonElement>("button"))
        .find((button) => button.textContent === "common.delete")
        ?.click();
    });
    expect(mocks.upsertSetting).toHaveBeenCalledTimes(1);
    expect(container.textContent).toContain("custom-email");
    expect(deleteTrigger).toBeDisabled();
    expect(
      document.querySelector<HTMLButtonElement>(
        '[role="dialog"] button:last-child'
      )
    ).toBeDisabled();
    await act(async () => finish());
    expect(container.textContent).not.toContain("custom-email");
  });

  test.each(["user", "workspace", "permission", "feature"])(
    "does not delete a semantic type after its %s ownership changes",
    async (change) => {
      mocks.getSettingByName.mockReturnValue({
        value: {
          value: {
            case: "semanticType",
            value: { types: [{ id: "custom-email", title: "Custom email" }] },
          },
        },
      });
      const { container } = await renderPage();
      const row = getRowById(container, "custom-email");
      act(() =>
        row
          ?.querySelector<HTMLButtonElement>(
            'button[aria-label="common.delete"]'
          )
          ?.click()
      );
      if (change === "user") mocks.userName = "users/another@example.com";
      if (change === "workspace") mocks.workspaceName = "workspaces/another";
      if (change === "permission") mocks.hasPermission = false;
      if (change === "feature") mocks.hasFeature = false;
      await act(async () => {
        document
          .querySelector<HTMLButtonElement>('[role="dialog"] button:last-child')
          ?.click();
      });
      expect(mocks.upsertSetting).not.toHaveBeenCalled();
      expect(container.textContent).toContain("custom-email");
      expect(document.querySelector('[role="dialog"]')?.textContent).toContain(
        "common.failed"
      );
    }
  );

  test("retains a semantic type and its confirmation when deletion fails", async () => {
    mocks.getSettingByName.mockReturnValue({
      value: {
        value: {
          case: "semanticType",
          value: {
            types: [{ id: "custom-email", title: "Custom email" }],
          },
        },
      },
    });
    mocks.upsertSetting.mockRejectedValueOnce(new Error("Unavailable"));
    const { container } = await renderPage();
    const row = getRowById(container, "custom-email");
    act(() =>
      row
        ?.querySelector<HTMLButtonElement>('button[aria-label="common.delete"]')
        ?.click()
    );
    await act(async () => {
      Array.from(document.querySelectorAll<HTMLButtonElement>("button"))
        .find((button) => button.textContent === "common.delete")
        ?.click();
    });
    expect(container.textContent).toContain("custom-email");
    const error = document.querySelector('[role="dialog"] [role="alert"]');
    expect(container.querySelector('[role="alert"]')).toBeNull();
    expect(error).toHaveTextContent("common.failed");
    expect(error).not.toHaveTextContent(
      "settings.sensitive-data.semantic-types.error.save-failed"
    );
    expect(error).toHaveTextContent("Unavailable");
    expect(mocks.pushNotification).toHaveBeenCalledWith(
      expect.objectContaining({ style: "CRITICAL", description: "Unavailable" })
    );

    await act(async () => {
      document
        .querySelector<HTMLButtonElement>('[role="dialog"] button:last-child')
        ?.click();
    });
    expect(mocks.upsertSetting).toHaveBeenCalledTimes(2);
    expect(container.textContent).not.toContain("custom-email");
    expect(document.querySelector('[role="alert"]')).toBeNull();
  });

  test("deletes only the confirmed custom semantic type while keeping other custom types intact", async () => {
    mocks.getSettingByName.mockReturnValue({
      value: {
        value: {
          case: "semanticType",
          value: {
            types: [
              { id: "type-a", title: "Type A" },
              { id: "type-b", title: "Type B" },
            ],
          },
        },
      },
    });
    const { container } = await renderPage();
    act(() =>
      getRowById(container, "type-a")
        ?.querySelector<HTMLButtonElement>('button[aria-label="common.delete"]')
        ?.click()
    );
    await act(async () => {
      Array.from(document.querySelectorAll<HTMLButtonElement>("button"))
        .find((button) => button.textContent === "common.delete")
        ?.click();
    });
    expect(mocks.upsertSetting).toHaveBeenCalledTimes(1);
    const savedTypes = (
      mocks.upsertSetting.mock.calls[0][0] as {
        value: {
          value: { value: { types: Array<{ id: string; title: string }> } };
        };
      }
    ).value.value.value.types;
    expect(savedTypes).toEqual([
      expect.objectContaining({ id: "type-b", title: "Type B" }),
    ]);
    expect(container.textContent).not.toContain("type-a");
    expect(container.textContent).toContain("type-b");
  });

  test("keeps the MD5 salt editable by the member but hidden from Agent DOM inspection", async () => {
    await renderPage();
    const secret = "PRIVATE_MD5_SALT";
    const draft = {
      ...draftFixture(),
      algorithm: {
        $typeName: "bytebase.v1.Algorithm",
        mask: {
          case: "md5Mask",
          value: { $typeName: "bytebase.v1.Algorithm.MD5Mask", salt: secret },
        },
      },
    };
    await act(async () => {
      await mocks.target?.open(draft, "chat-test", originFixture());
    });
    const saltInput = getSheetDialog()?.querySelector<HTMLInputElement>(
      'input[placeholder="settings.sensitive-data.algorithms.md5-mask.salt"]'
    );
    expect(saltInput?.value).toBe(secret);
    expect(saltInput?.disabled).toBe(false);
    expect(saltInput?.hasAttribute("data-agent-sensitive")).toBe(true);
    expect((await lazyExtractDomTree()).tree).not.toContain(secret);
    expect(JSON.stringify(await lazyExtractDomRefSuggestions())).not.toContain(
      secret
    );
    act(() => changeInput(saltInput ?? null, "member-updated-private-salt"));
    expect(saltInput?.value).toBe("member-updated-private-salt");
    expect(mocks.upsertSetting).not.toHaveBeenCalled();
  });

  test("rejects an Agent draft when its selected chat changes during validation", async () => {
    await renderPage();
    let finish!: (value: unknown) => void;
    mocks.validateDraft.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finish = resolve;
        })
    );
    const opening = mocks.target?.open(
      draftFixture(),
      "chat-test",
      originFixture()
    );
    mocks.currentChatId = "another-chat";
    finish(draftFixture());
    await expect(opening).rejects.toThrow();
    expect(getSheetDialog()).toBeNull();
    expect(mocks.upsertSetting).not.toHaveBeenCalled();
  });

  test.each(["archived", "workspace", "missing"])(
    "rejects an Agent draft with a %s source chat",
    async (change) => {
      await renderPage();
      if (change === "archived") mocks.chats[0].archived = true;
      if (change === "workspace")
        mocks.chats[0].workspaceName = "workspaces/another";
      if (change === "missing") mocks.chats = [];
      await expect(
        mocks.target?.open(draftFixture(), "chat-test", originFixture())
      ).rejects.toThrow();
      expect(mocks.validateDraft).not.toHaveBeenCalled();
    }
  );

  test("preserves a member-edited icon when saving an Agent semantic type", async () => {
    await renderPage();
    await act(async () => {
      await mocks.target?.open(draftFixture(), "chat-test", originFixture());
    });
    const icon = "data:image/png;base64,eA==";
    vi.spyOn(FileReader.prototype, "readAsDataURL").mockImplementation(
      function (this: FileReader) {
        Object.defineProperty(this, "result", { value: icon });
        this.onload?.call(
          this,
          new ProgressEvent("load") as ProgressEvent<FileReader>
        );
      }
    );
    const fileInput =
      getSheetDialog()?.querySelector<HTMLInputElement>('input[type="file"]');
    expect(fileInput).not.toBeNull();
    Object.defineProperty(fileInput, "files", {
      configurable: true,
      value: [new File(["x"], "icon.png", { type: "image/png" })],
    });
    await act(async () => {
      fileInput?.dispatchEvent(new Event("change", { bubbles: true }));
    });
    await act(async () => {
      getSheetSubmitButton()?.click();
      await Promise.resolve();
    });
    const request = mocks.upsertSetting.mock.calls.at(-1)?.[0] as
      | { value: { value: { value: { types: Array<{ icon: string }> } } } }
      | undefined;
    expect(request?.value.value.value.types.at(-1)?.icon).toBe(icon);
  });

  test("opens an Agent type as a prefilled sheet and saves only after native confirmation", async () => {
    const { container } = await renderPage();
    expect(mocks.target).toBeDefined();
    const before = await mocks.target?.getSnapshot();
    expect(before?.busy).toBe(false);

    await act(async () => {
      await mocks.target?.open(draftFixture(), "chat-test", originFixture());
    });
    expect(mocks.upsertSetting).not.toHaveBeenCalled();
    expect(getSheetTitleInput()?.value).toBe("Custom email");
    expect((await mocks.target?.getSnapshot())?.busy).toBe(true);

    await act(async () => {
      getSheetSubmitButton()?.click();
      await Promise.resolve();
    });
    expect(mocks.upsertSetting).toHaveBeenCalledTimes(1);
    expect(mocks.recordHandoff).toHaveBeenCalledWith(
      "chat-test",
      "message-test",
      "draft-test",
      "created"
    );
    expect(getSheetTitleInput()).toBeNull();
    expect(getRowIds(container)[0]).toBe(draftFixture().id);
  });

  test("allows native form confirmation after the member switches Agent chats", async () => {
    await renderPage();
    await act(async () => {
      await mocks.target?.open(draftFixture(), "chat-test", originFixture());
    });
    mocks.currentChatId = "another-chat";
    await act(async () => {
      getSheetSubmitButton()?.click();
      await Promise.resolve();
    });
    expect(mocks.upsertSetting).toHaveBeenCalledTimes(1);
    expect(mocks.recordHandoff).toHaveBeenCalledWith(
      "chat-test",
      "message-test",
      "draft-test",
      "created"
    );
  });

  test("finishes a saved Agent type despite receipt persistence failure", async () => {
    const { container } = await renderPage();
    await act(async () => {
      await mocks.target?.open(draftFixture(), "chat-test", originFixture());
    });
    mocks.recordHandoff.mockImplementationOnce(() => {
      throw new DOMException("Storage quota exhausted", "QuotaExceededError");
    });

    await act(async () => {
      getSheetSubmitButton()?.click();
      await Promise.resolve();
    });

    expect(mocks.upsertSetting).toHaveBeenCalledTimes(1);
    const request = mocks.upsertSetting.mock.calls[0][0] as {
      value: { value: { value: { types: Array<{ id: string }> } } };
    };
    expect(request.value.value.value.types.map(({ id }) => id)).toEqual([
      "329ea6d8-86f1-4c50-9541-c73b61403816",
    ]);
    expect(container.textContent).not.toContain(
      "agent.semantic-type-draft.save-failed"
    );
    const savedRow = getRowById(container, draftFixture().id);
    expect(savedRow?.textContent).toContain("Custom email");
    expect((await mocks.target?.getSnapshot())?.busy).toBe(false);
    expect(mocks.useUnsavedChangesGuard).toHaveBeenLastCalledWith(false);
  });

  test("reads semantic types once at save and preserves fresh types with duplicate titles and algorithms", async () => {
    await renderPage();
    await act(async () => {
      await mocks.target?.open(draftFixture(), "chat-test", originFixture());
    });
    const existing = { ...draftFixture(), id: "other-custom-type" };
    mocks.getSetting.mockResolvedValue({
      value: { value: { case: "semanticType", value: { types: [existing] } } },
    });
    mocks.getSetting.mockClear();
    await act(async () => {
      getSheetSubmitButton()?.click();
      await Promise.resolve();
    });
    expect(mocks.getSetting).toHaveBeenCalledTimes(1);
    const request = mocks.upsertSetting.mock.calls.at(-1)?.[0] as
      | {
          value: {
            value: { value: { types: Array<{ id: string; title: string }> } };
          };
        }
      | undefined;
    expect(request?.value.value.value.types.map(({ id }) => id)).toEqual([
      "other-custom-type",
      draftFixture().id,
    ]);
    expect(request?.value.value.value.types.map(({ title }) => title)).toEqual([
      "Custom email",
      "Custom email",
    ]);
  });

  test.each(["create", "edit"])(
    "refuses Agent opening while a manual %s sheet is open",
    async (mode) => {
      if (mode === "edit") {
        mocks.getSettingByName.mockReturnValue({
          value: {
            value: {
              case: "semanticType",
              value: {
                types: [{ id: "existing-custom", title: "Existing type" }],
              },
            },
          },
        });
      }
      const { container } = await renderPage();
      act(() => {
        if (mode === "create") {
          getCreateButton(container)?.click();
        } else {
          getRowById(container, "existing-custom")
            ?.querySelector<HTMLButtonElement>(
              'button[aria-label="common.edit"]'
            )
            ?.click();
        }
      });
      await expect(
        mocks.target?.open(draftFixture(), "chat-test", originFixture())
      ).rejects.toThrow();
      expect(getSheetTitleInput()?.value).toBe(
        mode === "create" ? "" : "Existing type"
      );
      expect(mocks.upsertSetting).not.toHaveBeenCalled();
    }
  );

  test("rejects a stale source identity before opening any sheet", async () => {
    await renderPage();
    await expect(
      mocks.target?.open(draftFixture(), "chat-test", {
        ...originFixture(),
        userName: "users/another@example.com",
      })
    ).rejects.toMatchObject({ name: "DraftHandoffBlockedError" });
    expect(mocks.validateDraft).not.toHaveBeenCalled();
    expect((await mocks.target?.getSnapshot())?.busy).toBe(false);
  });

  test("rejects an Agent open after the owning page unmounts", async () => {
    const { root } = await renderPage();
    const target = mocks.target;
    act(() => root.unmount());
    roots.splice(roots.indexOf(root), 1);
    await expect(
      target?.open(draftFixture(), "chat-test", originFixture())
    ).rejects.toThrow();
    expect(mocks.validateDraft).not.toHaveBeenCalled();
  });

  test("refuses to replace a sheet opened while an Agent draft is being validated", async () => {
    const { container } = await renderPage();
    let resolve!: (value: unknown) => void;
    mocks.validateDraft.mockImplementationOnce(
      () =>
        new Promise((done) => {
          resolve = done;
        })
    );
    const opening = mocks.target?.open(
      draftFixture(),
      "chat-test",
      originFixture()
    );
    act(() => getCreateButton(container)?.click());
    resolve(draftFixture());
    await expect(opening).rejects.toMatchObject({
      name: "DraftHandoffBlockedError",
    });
    expect(getSheetTitleInput()?.value).toBe("");
    expect(mocks.upsertSetting).not.toHaveBeenCalled();
  });

  test("retains an Agent draft and reports no Created receipt when save validation fails", async () => {
    const { container } = await renderPage();
    await act(async () => {
      await mocks.target?.open(draftFixture(), "chat-test", originFixture());
    });
    mocks.validateDraftForSave.mockRejectedValueOnce(
      new Error("Permission revoked")
    );
    await act(async () => {
      getSheetSubmitButton()?.click();
      await Promise.resolve();
    });
    expect(mocks.upsertSetting).not.toHaveBeenCalled();
    expect(mocks.recordHandoff).not.toHaveBeenCalled();
    const alert = getSheetDialog()?.querySelector('[role="alert"]');
    expect(alert).toHaveTextContent("agent.semantic-type-draft.save-failed");
    expect(alert).toHaveClass("border-error/40", "bg-error/10");
    expect(container.querySelector('[role="alert"]')).toBeNull();
    expect(getSheetTitleInput()).not.toBeNull();

    act(() => getSheetCancelButton()?.click());
    expect(document.querySelector('[role="alert"]')).toBeNull();
  });

  test("does not overwrite settings when the fresh semantic-type read is unavailable", async () => {
    await renderPage();
    await act(async () => {
      await mocks.target?.open(draftFixture(), "chat-test", originFixture());
    });
    mocks.getSetting.mockResolvedValue(undefined);
    await act(async () => {
      getSheetSubmitButton()?.click();
      await Promise.resolve();
    });
    expect(mocks.upsertSetting).not.toHaveBeenCalled();
    expect(mocks.recordHandoff).not.toHaveBeenCalled();
  });

  test("rejects a fresh type ID collision without saving", async () => {
    await renderPage();
    await act(async () => {
      await mocks.target?.open(draftFixture(), "chat-test", originFixture());
    });
    mocks.getSetting.mockResolvedValue({
      value: {
        value: { case: "semanticType", value: { types: [draftFixture()] } },
      },
    });
    await act(async () => {
      getSheetSubmitButton()?.click();
      await Promise.resolve();
    });
    expect(mocks.upsertSetting).not.toHaveBeenCalled();
    expect(mocks.recordHandoff).not.toHaveBeenCalled();
  });

  test("rechecks the owner after the final settings read before saving", async () => {
    await renderPage();
    await act(async () => {
      await mocks.target?.open(draftFixture(), "chat-test", originFixture());
    });
    let finish!: (value: unknown) => void;
    mocks.getSetting.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finish = resolve;
        })
    );
    await act(async () => {
      getSheetSubmitButton()?.click();
      await Promise.resolve();
    });
    mocks.userName = "users/another@example.com";
    await act(async () => {
      finish({
        value: { value: { case: "semanticType", value: { types: [] } } },
      });
      await Promise.resolve();
    });
    expect(mocks.upsertSetting).not.toHaveBeenCalled();
    expect(mocks.recordHandoff).not.toHaveBeenCalled();
  });

  test("keeps an Agent draft editable when the server rejects its save", async () => {
    await renderPage();
    await act(async () => {
      await mocks.target?.open(draftFixture(), "chat-test", originFixture());
    });
    mocks.upsertSetting.mockRejectedValueOnce(new Error("Request failed"));
    await act(async () => {
      getSheetSubmitButton()?.click();
      await Promise.resolve();
    });
    expect(getSheetTitleInput()?.disabled).toBe(false);
    expect(mocks.recordHandoff).not.toHaveBeenCalled();
    expect(getSheetDialog()?.textContent).toContain(
      "agent.semantic-type-draft.save-failed"
    );
    expect(mocks.pushNotification).not.toHaveBeenCalled();
  });

  test("editing the Agent draft algorithm inline does not save its type until Create is clicked", async () => {
    await renderPage();
    await act(async () => {
      await mocks.target?.open(draftFixture(), "chat-test", originFixture());
    });
    act(() =>
      changeInput(
        getSheetDialog()?.querySelector<HTMLInputElement>(
          'input[placeholder="settings.sensitive-data.algorithms.full-mask.substitution"]'
        ) ?? null,
        "redacted"
      )
    );
    expect(mocks.upsertSetting).not.toHaveBeenCalled();
    await act(async () => {
      getSheetSubmitButton()?.click();
      await Promise.resolve();
    });
    expect(mocks.validateDraftForSave).toHaveBeenLastCalledWith(
      expect.objectContaining({
        algorithm: expect.objectContaining({
          mask: expect.objectContaining({
            case: "fullMask",
            value: expect.objectContaining({ substitution: "redacted" }),
          }),
        }),
      }),
      originFixture()
    );
  });

  test("leaves notification to the RPC when access changes after the draft write starts", async () => {
    await renderPage();
    await act(async () => {
      await mocks.target?.open(draftFixture(), "chat-test", originFixture());
    });
    mocks.upsertSetting.mockImplementationOnce(async () => {
      mocks.hasPermission = false;
      throw new Error("Request failed");
    });
    await act(async () => {
      getSheetSubmitButton()?.click();
    });
    expect(mocks.upsertSetting).toHaveBeenCalledTimes(1);
    expect(getSheetDialog()?.querySelector('[role="alert"]')).toHaveTextContent(
      "agent.semantic-type-draft.save-failed"
    );
    expect(mocks.pushNotification).not.toHaveBeenCalled();
    expect(mocks.recordHandoff).not.toHaveBeenCalled();
  });

  test.each([
    "user",
    "workspace",
    "permission",
    "feature",
    "subscription refresh",
  ])("blocks saving after %s eligibility changes", async (change) => {
    await renderPage();
    await act(async () => {
      await mocks.target?.open(draftFixture(), "chat-test", originFixture());
    });
    if (change === "user") mocks.userName = "users/another@example.com";
    if (change === "workspace") mocks.workspaceName = "workspaces/another";
    if (change === "permission") mocks.hasPermission = false;
    if (change === "feature") mocks.hasFeature = false;
    if (change === "subscription refresh") {
      mocks.validateDraftForSave.mockImplementationOnce(async () => {
        mocks.hasFeature = false;
        throw new Error("Masking is unavailable");
      });
    }
    await act(async () => {
      getSheetSubmitButton()?.click();
      await Promise.resolve();
    });
    expect(mocks.upsertSetting).not.toHaveBeenCalled();
    expect(mocks.recordHandoff).not.toHaveBeenCalled();
    const alert = getSheetDialog()?.querySelector('[role="alert"]');
    if (change === "user" || change === "workspace") {
      expect(alert).toBeNull();
      expect(mocks.pushNotification).not.toHaveBeenCalled();
    } else {
      const detail =
        change === "permission"
          ? "common.missing-required-permission"
          : "agent.masking.unmask-method.exemption-feature-unavailable";
      expect(alert).toHaveTextContent("agent.semantic-type-draft.save-failed");
      expect(alert).toHaveTextContent(detail);
      expect(mocks.pushNotification).toHaveBeenCalledTimes(1);
      expect(mocks.pushNotification).toHaveBeenCalledWith(
        expect.objectContaining({
          style: "CRITICAL",
          title: "agent.semantic-type-draft.save-failed",
          description: detail,
        })
      );
    }
  });

  test("prevents duplicate saves and keeps the draft while the request is pending", async () => {
    await renderPage();
    await act(async () => {
      await mocks.target?.open(draftFixture(), "chat-test", originFixture());
    });
    let finish!: () => void;
    mocks.upsertSetting.mockImplementationOnce(
      () =>
        new Promise<void>((resolve) => {
          finish = resolve;
        })
    );
    await act(async () => {
      const button = getSheetSubmitButton();
      button?.click();
      button?.click();
      await Promise.resolve();
    });
    expect(mocks.upsertSetting).toHaveBeenCalledTimes(1);
    expect(mocks.recordHandoff).not.toHaveBeenCalled();
    expect(getSheetTitleInput()).not.toBeNull();
    await act(async () => {
      finish();
      await Promise.resolve();
    });
    expect(mocks.recordHandoff).toHaveBeenCalledTimes(1);
  });

  test("creates a manual semantic type in the sheet and places it above built-in types", async () => {
    const { container } = await renderPage();
    act(() => getCreateButton(container)?.click());
    act(() => changeInput(getSheetTitleInput(), "Manual type"));
    await act(async () => {
      getSheetSubmitButton()?.click();
      await Promise.resolve();
    });
    expect(mocks.upsertSetting).toHaveBeenCalledTimes(1);
    expect(mocks.validateDraft).not.toHaveBeenCalled();
    expect(mocks.recordHandoff).not.toHaveBeenCalled();
    const firstRow = container.querySelector("tbody tr");
    expect(firstRow?.textContent).toContain("Manual type");
    expect(getRowIds(container)[1]).toBe("bb.email");
  });

  test("lets the toolbar actions wrap within the available width", async () => {
    mocks.getSettingByName.mockReturnValue(undefined);
    const { container } = await renderPage();

    const createButton = getCreateButton(container);
    const group = createButton?.parentElement;
    expect(group?.classList.contains("flex-wrap")).toBe(true);
    expect(group?.classList.contains("gap-2")).toBe(true);
    expect(group?.classList.contains("min-w-0")).toBe(true);
    expect(group?.classList.contains("max-w-full")).toBe(true);
  });

  test("keeps the semantic type table horizontally scrollable on narrow screens", async () => {
    mocks.getOrFetchSettingByName.mockReturnValueOnce(new Promise(() => {}));
    const { container } = await renderPage();

    const table = container.querySelector("table");
    expect(table?.classList.contains("min-w-2xl")).toBe(true);
    expect(table?.parentElement?.classList.contains("overflow-x-auto")).toBe(
      true
    );
  });

  test("shows built-in semantic types without installing templates", async () => {
    mocks.getOrFetchSettingByName.mockReturnValueOnce(new Promise(() => {}));
    const { container } = await renderPage();

    const text = container.textContent ?? "";
    expect(text).toContain("bb.email");
    expect(text).toContain("bb.phone");
    expect(text).toContain("bb.sensitive");
    expect(text).not.toContain("bb.default");
    expect(text).not.toContain("bb.default-partial");
    expect(text).not.toContain(
      "settings.sensitive-data.semantic-types.use-predefined-type"
    );
  });

  test("does not duplicate built-in semantic types already stored in the workspace setting and places custom types first", async () => {
    mocks.getSettingByName.mockReturnValue({
      value: {
        value: {
          case: "semanticType",
          value: {
            types: [
              { id: "bb.default", title: "Stored default" },
              { id: "bb.default-partial", title: "Stored partial default" },
              { id: "bb.email", title: "Stored email" },
              { id: "email", title: "Email" },
            ],
          },
        },
      },
    });
    const { container } = await renderPage();

    expect(getRowIds(container)).toEqual([
      "email",
      "bb.email",
      "bb.phone",
      "bb.person_name",
      "bb.address",
      "bb.birth_date",
      "bb.national_id",
      "bb.credit_card",
      "bb.bank_account",
      "bb.ip_address",
      "bb.secret",
      "bb.sensitive",
    ]);
  });

  test("shows an inline validation error beside Title when submitting an empty semantic type", async () => {
    const { container } = await renderPage();
    act(() => getCreateButton(container)?.click());

    await act(async () => {
      getSheetSubmitButton()?.click();
    });
    const error = getSheetDialog()?.querySelector('[role="alert"]');
    expect(error).toHaveTextContent(
      "settings.sensitive-data.semantic-types.error.title-required"
    );
    const titleInput = getSheetTitleInput();
    expect(titleInput?.getAttribute("aria-invalid")).toBe("true");
    expect(titleInput?.getAttribute("aria-describedby")).toBe(error?.id);
    expect(getSheetSubmitButton()?.disabled).toBe(true);
    expect(mocks.upsertSetting).not.toHaveBeenCalled();
  });

  test("guards navigation while a semantic type is being created or edited", async () => {
    mocks.getSettingByName.mockReturnValue({
      value: {
        value: {
          case: "semanticType",
          value: { types: [{ id: "email", title: "Email" }] },
        },
      },
    });
    const { container } = await renderPage();

    expect(mocks.useUnsavedChangesGuard).toHaveBeenLastCalledWith(false);

    act(() => getCreateButton(container)?.click());
    expect(mocks.useUnsavedChangesGuard).toHaveBeenLastCalledWith(true);

    act(() => getSheetCancelButton()?.click());
    expect(mocks.useUnsavedChangesGuard).toHaveBeenLastCalledWith(false);

    act(() =>
      getRowById(container, "email")
        ?.querySelector<HTMLButtonElement>('button[aria-label="common.edit"]')
        ?.click()
    );
    expect(mocks.useUnsavedChangesGuard).toHaveBeenLastCalledWith(false);

    act(() => changeInput(getSheetTitleInput(), "Email address"));
    expect(mocks.useUnsavedChangesGuard).toHaveBeenLastCalledWith(true);
  });

  test("preserves non-built-in bb-prefixed semantic types when saving", async () => {
    mocks.getSettingByName.mockReturnValue({
      value: {
        value: {
          case: "semanticType",
          value: {
            types: [
              { id: "bb.customer", title: "Customer" },
              { id: "email", title: "Email" },
            ],
          },
        },
      },
    });
    const { container } = await renderPage();

    act(() =>
      getRowById(container, "email")
        ?.querySelector<HTMLButtonElement>('button[aria-label="common.edit"]')
        ?.click()
    );
    act(() => changeInput(getSheetTitleInput(), "Email address"));
    expect(getSheetSubmitButton()?.disabled).toBe(false);
    await act(async () => {
      getSheetSubmitButton()?.click();
      await Promise.resolve();
    });

    const request = mocks.upsertSetting.mock.calls.at(-1)?.[0] as
      | {
          value?: {
            value?: {
              value?: { types?: Array<{ id: string }> };
            };
          };
        }
      | undefined;
    expect(request?.value?.value?.value?.types?.map(({ id }) => id)).toEqual([
      "bb.customer",
      "email",
    ]);
  });

  test("displays the 11 new built-in entity types with Built-in badges, hides legacy defaults, and omits algorithm column when unused", async () => {
    const { container } = await renderPage();
    expect(getRowIds(container)).toEqual([
      "bb.email",
      "bb.phone",
      "bb.person_name",
      "bb.address",
      "bb.birth_date",
      "bb.national_id",
      "bb.credit_card",
      "bb.bank_account",
      "bb.ip_address",
      "bb.secret",
      "bb.sensitive",
    ]);
    expect(container.textContent).toContain(
      "settings.sensitive-data.semantic-types.built-in"
    );
    expect(container.textContent).not.toContain(
      "settings.sensitive-data.semantic-types.table.masking-algorithm"
    );
  });

  test("creates a new custom semantic type without an algorithm and removes legacy fallback algorithm via edit sheet", async () => {
    mocks.getSettingByName.mockReturnValue({
      value: {
        value: {
          case: "semanticType",
          value: {
            types: [
              {
                id: "legacy-custom",
                title: "Legacy Custom",
                algorithm: {
                  $typeName: "bytebase.v1.Algorithm",
                  mask: {
                    case: "fullMask",
                    value: {
                      $typeName: "bytebase.v1.Algorithm.FullMask",
                      substitution: "******",
                    },
                  },
                },
              },
            ],
          },
        },
      },
    });
    const { container } = await renderPage();

    // Existing legacy custom type shows the legacy fallback badge in the table.
    expect(container.textContent).toContain(
      "settings.sensitive-data.semantic-types.legacy-fallback-algorithm"
    );
    act(() =>
      getRowById(container, "legacy-custom")
        ?.querySelector<HTMLButtonElement>('button[aria-label="common.edit"]')
        ?.click()
    );
    const removeFallbackBtn = Array.from(
      getSheetDialog()?.querySelectorAll<HTMLButtonElement>("button") ?? []
    ).find(
      (button) =>
        button.textContent ===
        "settings.sensitive-data.semantic-types.remove-fallback-algorithm"
    );
    expect(removeFallbackBtn).toBeDefined();
    act(() => removeFallbackBtn?.click());
    await act(async () => {
      getSheetSubmitButton()?.click();
      await Promise.resolve();
    });

    const afterRemove = mocks.upsertSetting.mock.calls.at(-1)?.[0] as {
      value?: {
        value?: {
          value?: { types?: Array<{ id: string; algorithm?: unknown }> };
        };
      };
    };
    expect(
      afterRemove?.value?.value?.value?.types?.[0]?.algorithm
    ).toBeUndefined();
    expect(container.textContent).not.toContain(
      "settings.sensitive-data.semantic-types.legacy-fallback-algorithm"
    );

    // Creating a new custom semantic type does not ask for an algorithm and saves algorithm: undefined.
    act(() => getCreateButton(container)?.click());
    expect(getSheetDialog()?.textContent).not.toContain(
      "settings.sensitive-data.semantic-types.table.masking-algorithm"
    );
    act(() => changeInput(getSheetTitleInput(), "Employee ID"));
    await act(async () => {
      getSheetSubmitButton()?.click();
      await Promise.resolve();
    });
    const afterCreate = mocks.upsertSetting.mock.calls.at(-1)?.[0] as {
      value?: {
        value?: {
          value?: { types?: Array<{ title: string; algorithm?: unknown }> };
        };
      };
    };
    const created = afterCreate?.value?.value?.value?.types?.at(-1);
    expect(created?.title).toBe("Employee ID");
    expect(created?.algorithm).toBeUndefined();
  });

  test("shows a save failure only in the open sheet, preserves draft, and prevents double-submit while in-flight", async () => {
    let resolvePending: (() => void) | undefined;
    const { container } = await renderPage();

    mocks.upsertSetting.mockRejectedValueOnce(new Error("Write failed"));
    act(() => getCreateButton(container)?.click());
    act(() => changeInput(getSheetTitleInput(), "Tax ID"));
    await act(async () => {
      getSheetSubmitButton()?.click();
      await Promise.resolve();
    });
    expect(getSheetTitleInput()?.value).toBe("Tax ID");
    expect(getSheetDialog()?.querySelector('[role="alert"]')).toHaveTextContent(
      "Write failed"
    );
    expect(container.querySelector('[role="alert"]')).toBeNull();
    expect(mocks.pushNotification).toHaveBeenCalledWith(
      expect.objectContaining({ style: "CRITICAL", description: "Write failed" })
    );

    // While a save is in-flight, duplicate clicks do not trigger a second upsertSetting call.
    mocks.upsertSetting.mockClear();
    mocks.upsertSetting.mockImplementationOnce(
      () =>
        new Promise<void>((resolve) => {
          resolvePending = resolve;
        })
    );
    const submitBtn = getSheetSubmitButton();
    act(() => {
      submitBtn?.click();
      submitBtn?.click();
    });
    expect(mocks.upsertSetting).toHaveBeenCalledTimes(1);
    expect(submitBtn?.disabled).toBe(true);
    await act(async () => {
      resolvePending?.();
      await Promise.resolve();
    });
    expect(container.textContent).toContain("Tax ID");
    expect(document.querySelector('[role="alert"]')).toBeNull();
  });

  test("shows a validation error in the sheet when an uploaded icon file exceeds 2 MiB", async () => {
    const { container } = await renderPage();
    act(() => getCreateButton(container)?.click());

    const fileInput = getSheetDialog()?.querySelector<HTMLInputElement>(
      'input[type="file"][aria-label="common.upload"]'
    );
    expect(fileInput).not.toBeNull();
    expect(fileInput?.className).toContain("sr-only");
    expect(fileInput?.closest("label")).not.toBeNull();

    const oversized = new File(["x"], "huge.png", { type: "image/png" });
    Object.defineProperty(oversized, "size", { value: 3 * 1024 * 1024 });
    Object.defineProperty(fileInput, "files", {
      value: [oversized],
      configurable: true,
    });
    await act(async () => {
      fileInput?.dispatchEvent(new Event("change", { bubbles: true }));
      await Promise.resolve();
    });

    const errorEl = getSheetDialog()?.querySelector<HTMLElement>(
      '[role="alert"]'
    );
    expect(errorEl?.textContent).toContain(
      "settings.sensitive-data.semantic-types.error.icon-too-large"
    );
    expect(fileInput?.getAttribute("aria-invalid")).toBe("true");
    expect(fileInput?.getAttribute("aria-describedby")).toBe(errorEl?.id);
  });
});
