import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, test, vi } from "vitest";
import {
  type SharePointSetting,
  SharePointSettingSchema,
} from "@/types/proto-es/v1/setting_service_pb";

const mocks = vi.hoisted(() => ({
  read: vi.fn(),
  stored: undefined as SharePointSetting | undefined,
}));

vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));
vi.mock("@/components/FeatureAttention", () => ({
  FeatureAttention: () => null,
}));
vi.mock("@/hooks/useAppState", () => ({ usePlanFeature: () => true }));
vi.mock("@/utils", () => ({ hasWorkspacePermissionV2: () => true }));
vi.mock("./SharePointSheet", () => ({
  SharePointSheet: ({ open }: { open: boolean }) =>
    open ? <div>sharepoint-sheet</div> : null,
}));
vi.mock("@/stores/app", () => {
  const state = () => ({
    settingsByName: {},
    getSettingByName: () =>
      mocks.stored && {
        value: {
          value: { case: "export", value: { sharepoint: mocks.stored } },
        },
      },
    getOrFetchSettingByName: mocks.read,
  });
  return {
    useAppStore: Object.assign(
      (selector: (s: ReturnType<typeof state>) => unknown) => selector(state()),
      { getState: state }
    ),
  };
});

import { ExportDestinationsPage } from "./ExportDestinationsPage";

describe("ExportDestinationsPage", () => {
  beforeEach(() => {
    mocks.stored = undefined;
    mocks.read.mockReset().mockResolvedValue(undefined);
  });

  test("links to the SharePoint guide", () => {
    render(<ExportDestinationsPage />);
    expect(
      screen.getByRole("link", { name: "common.learn-more" })
    ).toHaveAttribute(
      "href",
      "https://docs.bytebase.com/security/database-permission/export/sharepoint?source=console"
    );
  });

  test("offers to configure SharePoint when it is not set up", async () => {
    mocks.read.mockRejectedValueOnce(new ConnectError("Not set", Code.NotFound));
    render(<ExportDestinationsPage />);
    expect(
      (
        await screen.findAllByText("settings.export-destinations.not-configured")
      ).length
    ).toBeGreaterThan(0);
    fireEvent.click(
      screen.getByRole("button", {
        name: "common.configure export-data.destination.sharepoint",
      })
    );
    expect(screen.getByText("sharepoint-sheet")).toBeInTheDocument();
  });

  test("does not offer setup after a failed read and retries without losing a stored secret", async () => {
    mocks.read.mockRejectedValueOnce(new ConnectError("Offline", Code.Unavailable));
    render(<ExportDestinationsPage />);
    const retry = await screen.findByRole("button", { name: "common.retry" });
    expect(mocks.read).toHaveBeenCalledWith(expect.anything(), { byCaller: true });
    expect(screen.queryByText("settings.export-destinations.not-configured")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /common.configure/ })).not.toBeInTheDocument();
    mocks.stored = create(SharePointSettingSchema, {
      tenantId: "tenant", clientId: "client", clientSecretSet: true,
    });
    fireEvent.click(retry);
    expect(await screen.findByRole("button", {
      name: "common.edit export-data.destination.sharepoint",
    })).toBeEnabled();
    expect(mocks.read).toHaveBeenCalledTimes(2);
  });

  test("shows a configured SharePoint application", async () => {
    mocks.stored = create(SharePointSettingSchema, {
      tenantId: "tenant",
      clientId: "client",
      clientSecretSet: true,
    });
    render(<ExportDestinationsPage />);
    expect(
      (await screen.findAllByText("settings.export-destinations.configured"))
        .length
    ).toBeGreaterThan(0);
    expect(
      screen.getByRole("button", {
        name: "common.edit export-data.destination.sharepoint",
      })
    ).toBeInTheDocument();
  });
});
