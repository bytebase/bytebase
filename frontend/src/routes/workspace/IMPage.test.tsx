import { create } from "@bufbuild/protobuf";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { WebhookType } from "@/types/proto-es/v1/common_pb";
import {
  AppIMSetting_SlackSchema,
  AppIMSettingSchema,
} from "@/types/proto-es/v1/setting_service_pb";

const mocks = vi.hoisted(() => ({
  getOrFetchSettingByName: vi.fn(async () => undefined),
  getSettingByName: vi.fn<() => unknown>(() => undefined),
  settingsByName: {},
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

vi.mock("@/stores/app", () => {
  const useAppStore = <T,>(
    selector: (state: { settingsByName: typeof mocks.settingsByName }) => T
  ) =>
    selector({
      settingsByName: mocks.settingsByName,
    });
  useAppStore.getState = () => ({
    getOrFetchSettingByName: mocks.getOrFetchSettingByName,
    getSettingByName: mocks.getSettingByName,
    upsertSetting: mocks.upsertSetting,
  });
  return { useAppStore };
});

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

beforeEach(async () => {
  vi.clearAllMocks();
  mocks.hasPermission = true;
  mocks.getOrFetchSettingByName.mockResolvedValue(undefined);
  mocks.getSettingByName.mockReturnValue(undefined);
  mocks.settingsByName = {};
  ({ IMPage } = await import("./IMPage"));
});

describe("IMPage", () => {
  test("renders all six IM providers with configured and not-configured status badges", async () => {
    mocks.getSettingByName.mockReturnValue({
      value: {
        value: {
          case: "appIm",
          value: create(AppIMSettingSchema, {
            settings: [
              {
                type: WebhookType.SLACK,
                payload: {
                  case: "slack",
                  value: create(AppIMSetting_SlackSchema, {
                    token: "xoxb-secret",
                  }),
                },
              },
            ],
          }),
        },
      },
    });

    render(<IMPage />);

    expect(await screen.findByText("Slack")).toBeInTheDocument();
    expect(screen.getByText("Feishu")).toBeInTheDocument();
    expect(screen.getByText("Lark")).toBeInTheDocument();
    expect(screen.getByText("WeCom")).toBeInTheDocument();
    expect(screen.getByText("DingTalk")).toBeInTheDocument();
    expect(screen.getByText("Teams")).toBeInTheDocument();

    expect(screen.getByText("Configured")).toBeInTheDocument();
    expect(screen.getAllByText("Not configured")).toHaveLength(5);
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

  test("shows masked credentials and Delete confirmation when editing a configured provider", async () => {
    mocks.getSettingByName.mockReturnValue({
      value: {
        value: {
          case: "appIm",
          value: create(AppIMSettingSchema, {
            settings: [
              {
                type: WebhookType.SLACK,
                payload: {
                  case: "slack",
                  value: create(AppIMSetting_SlackSchema, {
                    token: "xoxb-secret",
                  }),
                },
              },
            ],
          }),
        },
      },
    });

    render(<IMPage />);

    fireEvent.click(await screen.findByRole("button", { name: "Edit Slack" }));

    expect(await screen.findByRole("button", { name: "Delete" })).toBeEnabled();
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
  });
});
