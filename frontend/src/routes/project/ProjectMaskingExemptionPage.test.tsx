import { act, fireEvent, render, screen } from "@testing-library/react";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { ProjectMaskingExemptionPage } from "./ProjectMaskingExemptionPage";

type PolicyFixture = { policy: { case: string; value: { exemptions: Array<{ members: string[]; condition: { expression: string; description: string } }> } } };
const mocks = vi.hoisted(() => ({
  permission: true,
  cachedPolicy: undefined as PolicyFixture | undefined,
  read: vi.fn(),
  write: vi.fn(),
  convert: vi.fn(async (expressions: string[]) => expressions.map(() => undefined)),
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
vi.mock("@/utils/issue/cel", () => ({ batchConvertFromCELString: mocks.convert }));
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
    fetchPolicyByParentAndType: mocks.read,
    getPolicyByParentAndType: () => mocks.cachedPolicy,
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
  mocks.cachedPolicy = undefined;
  mocks.read.mockReset().mockResolvedValue(policy());
  mocks.write.mockReset().mockResolvedValue(undefined);
  mocks.convert.mockReset().mockImplementation(async (expressions: string[]) => expressions.map(() => undefined));
  mocks.groups.mockReset().mockResolvedValue([]);
});

describe("ProjectMaskingExemptionPage revocation scope", () => {
  test.each(["rejected", "unverified"])("finishes a %s initial load and retries the policy read", async (outcome) => {
    if (outcome === "rejected") mocks.read.mockRejectedValueOnce(new Error("Policy read unavailable"));
    else mocks.read.mockResolvedValueOnce(undefined);
    const page = render(<ProjectMaskingExemptionPage projectId="a" />);

    expect(await screen.findByRole("alert")).toHaveTextContent("common.failed");
    expect(page.container.querySelector(".animate-spin")).toBeNull();
    expect(screen.queryByRole("button", { name: "common.revoke" })).toBeNull();
    expect(screen.queryByText("project.masking-exemption.no-exemptions")).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "common.retry" }));
    expect((await screen.findAllByRole("button", { name: "common.revoke" }))[0]).toBeEnabled();
    expect(screen.queryByRole("alert")).toBeNull();
    expect(mocks.write).not.toHaveBeenCalled();
  });

  test("an authoritatively absent policy finishes as an empty list", async () => {
    mocks.read.mockResolvedValueOnce(null);
    const page = render(<ProjectMaskingExemptionPage projectId="a" />);
    expect((await screen.findAllByText("project.masking-exemption.no-exemptions")).length).toBe(1);
    expect(page.container.querySelector(".animate-spin")).toBeNull();
    expect(screen.queryByRole("alert")).toBeNull();
    expect(mocks.write).not.toHaveBeenCalled();
  });

  test("starts only one policy retry while its read is pending", async () => {
    mocks.read.mockRejectedValueOnce(new Error("Policy read unavailable"));
    render(<ProjectMaskingExemptionPage projectId="a" />);
    const retry = await screen.findByRole("button", { name: "common.retry" });
    expect(retry).toHaveClass("min-h-7", "whitespace-normal", "text-xs");
    let finish!: (value: PolicyFixture) => void;
    mocks.read.mockImplementation(() => new Promise<PolicyFixture>((resolve) => { finish = resolve; }));
    act(() => { retry.click(); retry.click(); });
    expect(mocks.read).toHaveBeenCalledTimes(2);
    await act(async () => finish(policy()));
    const member=await screen.findByTestId("exemption-member-item");
    expect(member.tagName).toBe("BUTTON");
    expect(member).toHaveAttribute("aria-pressed","true");
    expect((await screen.findAllByRole("button", { name: "common.revoke" }))[0]).toBeEnabled();
  });

  test.each(["CEL", "groups"])("can retry a failed %s load", async (dependency) => {
    const failed = dependency === "CEL" ? mocks.convert : mocks.groups;
    failed.mockRejectedValueOnce(new Error(`${dependency} unavailable`));
    const page = render(<ProjectMaskingExemptionPage projectId="a" />);
    expect(await screen.findByRole("alert")).toHaveTextContent(`${dependency} unavailable`);
    expect(page.container.querySelector(".animate-spin")).toBeNull();
    expect(screen.queryByRole("button", { name: "common.revoke" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "common.retry" }));
    expect((await screen.findAllByRole("button", { name: "common.revoke" }))[0]).toBeEnabled();
    expect(screen.queryByRole("alert")).toBeNull();
    expect(mocks.write).not.toHaveBeenCalled();
  });

  test("keeps prior grants read-only after a failed refresh until retry succeeds", async () => {
    const page = render(<ProjectMaskingExemptionPage projectId="a" />);
    fireEvent.click((await screen.findAllByRole("button", { name: "common.revoke" }))[0]);
    const originalConfirm = mocks.confirmation!.onConfirm;
    mocks.read.mockRejectedValueOnce(new Error("Refresh unavailable"));
    mocks.cachedPolicy = policy([firstExpression]);
    page.rerender(<ProjectMaskingExemptionPage projectId="a" />);

    expect(await screen.findByRole("alert")).toHaveTextContent("Refresh unavailable");
    expect(page.container.querySelector(".animate-spin")).toBeNull();
    expect(screen.getByText(firstExpression)).toBeInTheDocument();
    for (const button of screen.getAllByRole("button", { name: "common.revoke" })) {
      expect(button).toBeDisabled();
    }
    expect(mocks.confirmation!.open).toBe(false);
    await act(async () => { await originalConfirm(); });
    expect(mocks.write).not.toHaveBeenCalled();

    const nextExpression = 'resource.table_name == "fresh"';
    mocks.read.mockResolvedValue(policy([nextExpression]));
    fireEvent.click(screen.getByRole("button", { name: "common.retry" }));
    expect(await screen.findByText(nextExpression)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "common.revoke" })).toBeEnabled();
    await act(async () => { await originalConfirm(); });
    expect(mocks.write).not.toHaveBeenCalled();
  });

  test.each(["success", "failure"])("ignores a prior scope's late %s after recovering in another project", async (outcome) => {
    let resolveA!: (value: PolicyFixture) => void;
    let rejectA!: (error: Error) => void;
    const pendingA = new Promise<PolicyFixture>((resolve, reject) => { resolveA = resolve; rejectA = reject; });
    const nextExpression = 'resource.table_name == "b"';
    mocks.read.mockRejectedValueOnce(new Error("Project A unavailable"));
    const page = render(<ProjectMaskingExemptionPage projectId="a" />);
    expect(await screen.findByRole("alert")).toHaveTextContent("Project A unavailable");
    mocks.read.mockImplementation(({ parentPath }: { parentPath: string }) => parentPath === "projects/a" ? pendingA : Promise.resolve(policy([nextExpression])));

    fireEvent.click(screen.getByRole("button", { name: "common.retry" }));
    page.rerender(<ProjectMaskingExemptionPage projectId="b" />);
    expect(await screen.findByText(nextExpression)).toBeInTheDocument();
    await act(async () => {
      if (outcome === "success") resolveA(policy());
      else rejectA(new Error("Late project A failure"));
    });

    expect(screen.queryByRole("alert")).toBeNull();
    expect(screen.queryByText(firstExpression)).toBeNull();
    expect(screen.getByText(nextExpression)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "common.revoke" })).toBeEnabled();
    expect(mocks.write).not.toHaveBeenCalled();
  });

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
