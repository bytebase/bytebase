import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, beforeAll, expect, test, vi } from "vitest";
import i18n, { i18nReady } from "@/lib/i18n";
import { WorkloadIdentityConfig_ProviderType } from "@/types/proto-es/v1/workload_identity_service_pb";
import { DoneStep } from "./DoneStep";

vi.mock("@/app/router", () => ({
  router: {
    resolve: () => ({ href: "/settings/general#external-url" }),
    push: vi.fn(),
  },
}));
vi.mock("@/hooks/useAppState", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/hooks/useAppState")>()),
  useServerState: () => ({ externalUrl: "", needConfigureExternalUrl: true }),
}));
vi.mock("@/utils", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/utils")>()),
  hasWorkspacePermissionV2: () => true,
}));

beforeAll(async () => {
  await i18nReady;
  await i18n.changeLanguage("en-US");
});
afterEach(cleanup);

test("places external URL configuration below the placeholder warning", () => {
  render(
    <DoneStep
      email="automation@example.com"
      updated
      providerType={WorkloadIdentityConfig_ProviderType.GITHUB}
      fields={{ owner: "example-org", ownerId: "", repo: "example-app" }}
      subjectPattern="repo:example-org/example-app:*"
      audience="https://bytebase.example.com"
    />
  );
  const link = screen.getByRole("link", { name: "Configure now" });
  expect(link).toHaveAttribute("href", "/settings/general#external-url");
  expect(link.closest('[data-slot="alert-actions"]')).toHaveClass("mt-3");
  expect(link.closest('[role="alert"]')).toHaveTextContent("https://YOUR-BYTEBASE-URL");
});
