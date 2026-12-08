import { act, fireEvent, render, screen } from "@testing-library/react";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { ProjectMaskingExemptionPage } from "./ProjectMaskingExemptionPage";

type PolicyFixture = { policy: { case: string; value: { exemptions: Array<{ members: string[]; condition: { expression: string; description: string } }> } } };
const mocks = vi.hoisted(() => ({
  permission: true,
  read: vi.fn(),
  write: vi.fn(),
  groups: vi.fn(async () => []),
  confirmation: undefined as { open: boolean; onConfirm: () => Promise<unknown> } | undefined,
}));
vi.mock("react-i18next", () => ({ initReactI18next: { type: "3rdParty", init: () => undefined }, useTranslation: () => ({ t: (key: string) => key }) }));
vi.mock("@/app/router", () => ({ router: { push: vi.fn() } }));
vi.mock("@/components/AdvancedSearch", () => ({ AdvancedSearch: () => null, getValueFromScopes: () => "" }));
vi.mock("@/components/FeatureAttention", () => ({ FeatureAttention: () => null }));
vi.mock("@/components/FeatureBadge", () => ({ FeatureBadge: () => null }));
vi.mock("@/components/UserHoverCard", () => ({ UserHoverCard: ({ children }: { children: ReactNode }) => children }));
vi.mock("@/components/ui/feature-modal", () => ({ FeatureModal: () => null }));
vi.mock("@/components/ui/confirmation-popover", () => ({ ConfirmationPopover: (props: NonNullable<typeof mocks.confirmation>) => { mocks.confirmation = props; return null; } }));
vi.mock("@/modules/agent/components/AgentPageHelpButton", () => ({ AgentPageHelpButton: () => null }));
vi.mock("@/hooks/useAppState", () => ({ useCurrentUser: () => ({ name: "users/member@example.com" }) }));
vi.mock("@/hooks/useProjectByName", () => ({ useProjectByName: (name: string) => ({ name }) }));
vi.mock("@/hooks/useTimeReading", () => ({ useTimeReading: () => undefined }));
vi.mock("@/utils/issue/cel", () => ({ batchConvertFromCELString: async (expressions: string[]) => expressions.map(() => undefined) }));
vi.mock("@/utils", async (original) => ({ ...(await original<typeof import("@/utils")>()), hasProjectPermissionV2: () => mocks.permission }));
vi.mock("@/stores", () => ({ extractUserEmail: (member: string) => member.replace(/^user:/, ""), pushNotification: vi.fn() }));
vi.mock("@/stores/app", () => {
  const state = {
    projectsByName: {},
    listUsers: vi.fn(),
    hasFeature: () => true,
    getProjectByName: (name: string) => ({ name }),
    getOrFetchSettingByName: vi.fn(),
    getOrFetchPolicyByParentAndType: mocks.read,
    getPolicyByParentAndType: () => undefined,
    batchGetOrFetchGroups: mocks.groups,
    upsertPolicy: mocks.write,
  };
  return { useAppStore: Object.assign((select: (value: typeof state) => unknown) => select(state), { getState: () => state }) };
});

const firstExpression = 'resource.table_name == "a"';
const secondExpression = 'resource.table_name=="a"';
const policy = (expressions = [firstExpression, secondExpression]): PolicyFixture => ({ policy: { case: "maskingExemptionPolicy", value: {
  exemptions: expressions.map((expression) => ({ members: ["user:member@example.com"], condition: { expression, description: "Grant reason" } })),
} } });

beforeEach(() => {
  vi.clearAllMocks();
  mocks.permission = true;
  mocks.read.mockReset().mockResolvedValue(policy());
  mocks.write.mockReset().mockResolvedValue(undefined);
});

describe("ProjectMaskingExemptionPage revocation scope", () => {
  test("cannot apply an A confirmation to B while B's authoritative list is loading", async () => {
    let finishB!: (value: PolicyFixture) => void;
    mocks.read.mockImplementation(({ parentPath, refresh }: { parentPath: string; refresh?: boolean }) => {
      if (parentPath === "projects/a") return Promise.resolve(policy());
      if (refresh) return new Promise<PolicyFixture>((resolve) => { finishB = resolve; });
      return Promise.resolve(policy(['resource.table_name == "b"']));
    });
    const page = render(<ProjectMaskingExemptionPage projectId="a" />);
    fireEvent.click((await screen.findAllByRole("button", { name: "common.revoke" }))[0]);
    const originalConfirm = mocks.confirmation!.onConfirm;
    page.rerender(<ProjectMaskingExemptionPage projectId="b" />);
    await act(async () => { await mocks.confirmation?.onConfirm(); await originalConfirm(); });
    const writes = mocks.write.mock.calls.length;
    const open = mocks.confirmation?.open;
    await act(async () => finishB(policy(['resource.table_name == "b"'])));
    expect(writes).toBe(0);
    expect(open).toBe(false);
  });

  test("revalidates route scope after the source policy read resolves", async () => {
    let finishRead!: (value: PolicyFixture) => void;
    mocks.read.mockImplementation(({ parentPath, refresh }: { parentPath: string; refresh?: boolean }) => {
      if (parentPath === "projects/a" && !refresh) return new Promise<PolicyFixture>((resolve) => { finishRead = resolve; });
      return Promise.resolve(policy());
    });
    const page = render(<ProjectMaskingExemptionPage projectId="a" />);
    fireEvent.click((await screen.findAllByRole("button", { name: "common.revoke" }))[0]);
    let submitted!: Promise<unknown>;
    act(() => { submitted = mocks.confirmation!.onConfirm(); });
    page.rerender(<ProjectMaskingExemptionPage projectId="b" />);
    await act(async () => { finishRead(policy()); await submitted; });
    expect(mocks.write).not.toHaveBeenCalled();
  });

  test("preserves exact CEL matching when revoking one grant in the current scope", async () => {
    render(<ProjectMaskingExemptionPage projectId="a" />);
    const condition = await screen.findByText(firstExpression);
    fireEvent.click(condition.closest('[data-testid="exemption-grant-card"]')!.querySelector("button")!);
    await act(async () => { await mocks.confirmation?.onConfirm(); });
    expect(mocks.write).toHaveBeenCalledWith(expect.objectContaining({ parentPath: "projects/a" }));
    const exemptions = mocks.write.mock.calls[0][0].policy.policy.value.exemptions;
    expect(exemptions).toHaveLength(1);
    expect(exemptions[0].condition.expression).toBe(secondExpression);
  });

  test("rechecks policy permission before revoking a loaded grant", async () => {
    render(<ProjectMaskingExemptionPage projectId="a" />);
    fireEvent.click((await screen.findAllByRole("button", { name: "common.revoke" }))[0]);
    mocks.permission = false;
    await act(async () => { await mocks.confirmation?.onConfirm(); });
    expect(mocks.write).not.toHaveBeenCalled();
  });
});
