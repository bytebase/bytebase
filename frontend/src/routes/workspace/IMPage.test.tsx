import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { WebhookType } from "@/types/proto-es/v1/common_pb";
import {
  AppIMSetting_FeishuSchema,
  AppIMSetting_SlackSchema,
  AppIMSettingSchema,
} from "@/types/proto-es/v1/setting_service_pb";

const mocks = vi.hoisted(() => ({
  getOrFetchSettingByName: vi.fn(async () => undefined),
  getSettingByName: vi.fn<() => unknown>(() => undefined),
  upsertSetting: vi.fn(async () => undefined),
  hasPermission: true,
}));

const t = vi.hoisted(
  () => (key: string, vars?: Record<string, unknown>) =>
    ({
      "common.cancel": "Cancel",
      "common.configure": "Configure",
      "common.delete": "Delete",
      "common.deleted": "Deleted",
      "common.edit": "Edit",
      "common.failed": "Failed",
      "common.learn-more": "Learn more",
      "common.retry": "Retry",
      "common.save": "Save",
      "common.sensitive-placeholder": "Sensitive - write only",
      "common.status": "Status",
      "common.updated": "Updated",
      "common.view": "View",
      "settings.export-destinations.configured": "Configured",
      "settings.export-destinations.not-configured": "Not configured",
      "settings.export-destinations.provider": "Provider",
      "settings.general.im.delete-title": `Delete ${vars?.name ?? ""} integration?`,
      "settings.im-integration.description": "IM integration description",
    })[key] ?? key
);

vi.mock("react-i18next", () => ({
  initReactI18next: {
    type: "3rdParty",
    init: vi.fn(),
  },
  useTranslation: () => ({ t }),
}));

vi.mock("@/hooks/useUnsavedChangesGuard", () => ({
  useUnsavedChangesGuard: vi.fn(),
}));

vi.mock("@/stores/app", () => ({
  useAppStore: Object.assign(
    (selector: (state: typeof mocks) => unknown) => selector(mocks),
    { getState: () => mocks }
  ),
}));

vi.mock("@/stores", () => ({
  pushNotification: vi.fn(),
}));

vi.mock("@/utils", () => ({
  hasWorkspacePermissionV2: () => mocks.hasPermission,
}));

vi.mock("@/assets/im/dingtalk.png", () => ({ default: "/dingtalk.png" }));
vi.mock("@/assets/im/feishu.webp", () => ({ default: "/feishu.webp" }));
vi.mock("@/assets/im/slack.png", () => ({ default: "/slack.png" }));
vi.mock("@/assets/im/teams.svg", () => ({ default: "/teams.svg" }));
vi.mock("@/assets/im/wecom.png", () => ({ default: "/wecom.png" }));

let IMPage: typeof import("./IMPage").IMPage;

const imSetting = (settings: MessageInitShape<typeof AppIMSettingSchema> = {}) => ({
  value: { value: { case: "appIm", value: create(AppIMSettingSchema, settings) } },
});

const slackSetting = imSetting({
  settings: [{
    type: WebhookType.SLACK,
    payload: { case: "slack", value: create(AppIMSetting_SlackSchema) },
  }],
});

beforeEach(async () => {
  vi.clearAllMocks();
  mocks.hasPermission = true;
  mocks.getOrFetchSettingByName.mockResolvedValue(undefined);
  mocks.getSettingByName.mockReturnValue(imSetting());
  ({ IMPage } = await import("./IMPage"));
});

describe("IMPage", () => {
  test("renders all six IM providers with configured and not-configured status badges", async () => {
    mocks.getSettingByName.mockReturnValue(slackSetting);

    render(<IMPage />);

    expect(await screen.findByText("Slack")).toBeInTheDocument();
    expect(screen.getByText("Feishu")).toBeInTheDocument();
    expect(screen.getByText("Lark")).toBeInTheDocument();
    expect(screen.getByText("WeCom")).toBeInTheDocument();
    expect(screen.getByText("DingTalk")).toBeInTheDocument();
    expect(screen.getByText("Teams")).toBeInTheDocument();

    expect(screen.getAllByText("Configured")).toHaveLength(2);
    expect(screen.getAllByText("Not configured")).toHaveLength(10);
    expect(
      screen.getByRole("button", { name: "Edit Slack" })
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Configure Feishu" })
    ).toBeInTheDocument();
  });

  test("opens a Sheet to configure an unconfigured provider and saves via upsertSetting", async () => {
    render(<IMPage />);

    const configureBtn = await screen.findByRole("button", {
      name: "Configure Slack",
    });
    fireEvent.click(configureBtn);

    const tokenInput = await screen.findByLabelText("Token");
    fireEvent.change(tokenInput, { target: { value: "xoxb-new-token" } });

    const saveBtn = screen.getByRole("button", { name: "Save" });
    expect(saveBtn).not.toBeDisabled();
    fireEvent.click(saveBtn);

    await waitFor(() => {
      expect(mocks.upsertSetting).toHaveBeenCalledTimes(1);
    });
  });

  test("distinguishes a failed load from an empty configuration and retries", async () => {
    mocks.getSettingByName.mockReturnValue(undefined);
    render(<IMPage />);
    const retry = await screen.findByRole("button", { name: "Retry" });
    expect(mocks.getOrFetchSettingByName).toHaveBeenCalledWith(expect.anything(), { byCaller: true });
    expect(screen.queryByText("Not configured")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Configure/ })).toBeNull();

    mocks.getSettingByName.mockReturnValue(slackSetting);
    fireEvent.click(retry);
    expect(await screen.findByRole("button", { name: "Edit Slack" })).toBeEnabled();
    expect(mocks.getOrFetchSettingByName).toHaveBeenCalledTimes(2);
  });

  test("requires a complete replacement of redacted credentials and retains failed edits", async () => {
    mocks.getSettingByName.mockReturnValue(imSetting({
      settings: [{
        type: WebhookType.FEISHU,
        payload: { case: "feishu", value: create(AppIMSetting_FeishuSchema) },
      }],
    }));
    mocks.upsertSetting.mockRejectedValueOnce(new Error("Could not save"));
    render(<IMPage />);
    fireEvent.click(await screen.findByRole("button", { name: "Edit Feishu" }));
    const id = await screen.findByLabelText("App ID");
    const secret = screen.getByLabelText("App Secret");
    const save = screen.getByRole("button", { name: "Save" });
    expect(screen.getByText("settings.im-integration.replace-credentials")).toBeVisible();
    expect(secret).toHaveValue("");
    fireEvent.change(id, { target: { value: "new-id" } });
    expect(save).toBeDisabled();
    fireEvent.change(secret, { target: { value: " " } });
    expect(save).toBeDisabled();
    fireEvent.click(save);
    expect(mocks.upsertSetting).not.toHaveBeenCalled();

    fireEvent.change(secret, { target: { value: "new-secret" } });
    fireEvent.click(save);
    expect(await screen.findByText("Could not save")).toBeVisible();
    expect(id).toHaveValue("new-id");
    expect(secret).toHaveValue("new-secret");
    expect(mocks.upsertSetting).toHaveBeenCalledWith(expect.objectContaining({
      updateMask: expect.objectContaining({ paths: ["value.app_im.feishu"] }),
      value: expect.objectContaining({ value: {
        case: "appIm",
        value: create(AppIMSettingSchema, { settings: [{
          type: WebhookType.FEISHU,
          payload: { case: "feishu", value: create(AppIMSetting_FeishuSchema, {
            appId: "new-id", appSecret: "new-secret",
          }) },
        }] }),
      } }),
    }));
  });

  test("keeps delete confirmation open after failure and retries without credentials", async () => {
    mocks.upsertSetting.mockRejectedValueOnce(new Error("Could not delete"));
    mocks.getSettingByName.mockReturnValue(slackSetting);

    render(<IMPage />);

    fireEvent.click(await screen.findByRole("button", { name: "Edit Slack" }));

    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
    fireEvent.click(await screen.findByRole("button", { name: "Delete" }));
    const confirm = screen.getAllByRole("button", { name: "Delete" }).at(-1)!;
    fireEvent.click(confirm);
    expect(await screen.findByText("Could not delete")).toBeVisible();
    expect(screen.getByText("Delete Slack integration?")).toBeVisible();
    expect(confirm).toBeEnabled();
    fireEvent.click(confirm);
    await waitFor(() => expect(screen.queryByLabelText("Token")).toBeNull());
    expect(mocks.upsertSetting).toHaveBeenCalledTimes(2);
    expect(mocks.upsertSetting).toHaveBeenLastCalledWith(expect.objectContaining({
      updateMask: expect.objectContaining({ paths: ["value.app_im.slack"] }),
      value: expect.objectContaining(imSetting().value),
    }));
  });
});
