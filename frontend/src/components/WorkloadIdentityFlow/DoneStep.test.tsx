import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, beforeAll, beforeEach, expect, test, vi } from "vitest";
import i18n, { i18nReady } from "@/lib/i18n";
import { WorkloadIdentityConfig_ProviderType } from "@/types/proto-es/v1/workload_identity_service_pb";
import { DoneStep } from "./DoneStep";

const mocks = vi.hoisted(() => ({ canConfigure: true }));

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
  hasWorkspacePermissionV2: () => mocks.canConfigure,
}));

beforeAll(async () => {
  await i18nReady;
  await i18n.changeLanguage("en-US");
});
afterEach(cleanup);
beforeEach(() => { mocks.canConfigure = true; });

function renderDoneStep(providerType = WorkloadIdentityConfig_ProviderType.GITHUB, updated = true) {
  return render(
    <DoneStep
      email="automation@example.com"
      updated={updated}
      providerType={providerType}
      fields={{ owner: "example-org", ownerId: "", repo: "example-app" }}
      subjectPattern="repo:example-org/example-app:*"
      audience="https://bytebase.example.com"
    />
  );
}

test("keeps email Copy content-sized within the compact identity field", () => {
  renderDoneStep(WorkloadIdentityConfig_ProviderType.GITHUB, false);

  const copy = screen.getByRole("button", { name: "Copy email" });
  expect(copy).toHaveClass("text-accent", "hover:underline", "h-auto", "p-0", "text-compact", "leading-5", "gap-1.5");
  expect(copy).not.toHaveClass("border-control-border", "bg-primary", "h-7", "px-2", "text-xs");
  expect(copy.parentElement).toHaveClass("min-h-8", "items-center", "py-1");
  expect(copy.querySelector("svg")).toHaveAttribute("width", "14");
  expect(copy.querySelector("svg")).toHaveAttribute("height", "14");
});

test.each([
  WorkloadIdentityConfig_ProviderType.GITHUB,
  WorkloadIdentityConfig_ProviderType.GITLAB,
])("uses a compact neutral configuration action for provider %s", (providerType) => {
  renderDoneStep(providerType);
  const link = screen.getByRole("link", { name: "Configure now" });
  expect(link.closest('[role="alert"]')).toHaveClass("py-3");
  expect(link.closest('[role="alert"]')).not.toHaveClass("py-1.5");
  expect(link).toHaveAttribute("href", "/settings/general#external-url");
  expect(link.closest('[data-slot="alert-actions"]')).toHaveClass("mt-3");
  expect(link.closest('[data-slot="alert-footer"]')).toBeTruthy();
  expect(link).toHaveClass("h-auto", "min-h-7", "text-xs", "leading-4", "px-2");
  expect(link).toHaveClass("border-control-border", "bg-background", "text-control");
  expect(link).not.toHaveClass("text-accent");
  expect(link.closest('[role="alert"]')).toHaveTextContent("https://YOUR-BYTEBASE-URL");
});

test("keeps the placeholder warning without configuration permission", () => {
  mocks.canConfigure = false;
  renderDoneStep();
  expect(screen.queryByRole("link", { name: "Configure now" })).toBeNull();
  const alert = screen.getByRole("alert");
  expect(alert).toHaveTextContent("https://YOUR-BYTEBASE-URL");
  expect(alert.querySelector('[data-slot="alert-footer"]')).toBeNull();
});
