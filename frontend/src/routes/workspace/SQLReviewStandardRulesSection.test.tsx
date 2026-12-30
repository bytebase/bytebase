import { create } from "@bufbuild/protobuf";
import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { type ReactNode, useState } from "react";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { STANDARD_RULE_TYPES } from "@/components/sql-review/standardRules";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  type Policy,
  PolicyResourceType,
  PolicySchema,
  PolicyType,
  ReviewRulePolicySchema,
} from "@/types/proto-es/v1/org_policy_service_pb";
import { ReviewRuleType } from "@/types/proto-es/v1/review_rule_pb";

const WORKSPACE = "workspaces/ws";

const mocks = vi.hoisted(() => ({
  permissions: {} as Record<string, boolean>,
  fetchPolicy: vi.fn(),
  upsertPolicy: vi.fn(),
  pushNotification: vi.fn(),
}));

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({ t: (key: string) => key }),
}));

vi.mock("@/hooks/useAppState", () => ({
  useWorkspaceResourceName: () => "workspaces/ws",
}));

vi.mock("@/utils", () => ({
  hasWorkspacePermissionV2: (permission: string) =>
    mocks.permissions[permission] ?? true,
}));

vi.mock("@/stores", () => ({ pushNotification: mocks.pushNotification }));

vi.mock("@/stores/app", async () => {
  const { create: createStore } = await import("zustand");
  type StorePolicy = import("@/types/proto-es/v1/org_policy_service_pb").Policy;
  const useAppStore = createStore<{
    policies: Record<string, StorePolicy>;
    getPolicyByParentAndType: (params: {
      parentPath: string;
    }) => StorePolicy | undefined;
    fetchPolicyByParentAndType: (params: {
      parentPath: string;
      refresh?: boolean;
    }) => Promise<StorePolicy | null | undefined>;
    upsertPolicy: (params: {
      parentPath: string;
      policy: Partial<StorePolicy>;
    }) => Promise<StorePolicy>;
  }>()((set, get) => ({
    policies: {},
    getPolicyByParentAndType: ({ parentPath }) => get().policies[parentPath],
    // A read of a policy that is not seeded fails.
    fetchPolicyByParentAndType: async (params) => {
      mocks.fetchPolicy(params);
      return get().policies[params.parentPath];
    },
    upsertPolicy: async (params) => {
      await mocks.upsertPolicy(params);
      const saved = params.policy as StorePolicy;
      set((state) => ({
        policies: { ...state.policies, [params.parentPath]: saved },
      }));
      return saved;
    },
  }));
  return { useAppStore };
});

const { useAppStore } = await import("@/stores/app");
// The mocked store holds only the policy cache.
const seedPolicies = (policies: Record<string, Policy>) =>
  (
    useAppStore as unknown as {
      setState: (state: { policies: Record<string, Policy> }) => void;
    }
  ).setState({ policies });
const { SQLReviewStandardRulesSection, useWorkspaceStandardRules } =
  await import("./SQLReviewStandardRulesSection");

const reviewRulePolicy = (
  rules: ReviewRuleType[],
  enforce = true
): Policy =>
  create(PolicySchema, {
    name: `${WORKSPACE}/policies/review_rule`,
    type: PolicyType.REVIEW_RULE,
    enforce,
    policy: {
      case: "reviewRulePolicy",
      value: create(ReviewRulePolicySchema, { rules }),
    },
  });

function Harness({
  titleSuffix,
  action,
}: {
  titleSuffix?: ReactNode;
  action?: ReactNode;
} = {}) {
  const standardRules = useWorkspaceStandardRules(true);
  const [saved, setSaved] = useState<boolean>();
  return (
    <>
      <SQLReviewStandardRulesSection
        standardRules={standardRules}
        titleSuffix={titleSuffix}
        action={action}
      />
      <output data-testid="dirty">{String(standardRules.isDirty)}</output>
      <output data-testid="saved">{String(saved)}</output>
      <button
        type="button"
        onClick={() => void standardRules.save().then(setSaved)}
      >
        save
      </button>
      <button type="button" onClick={standardRules.revert}>
        revert
      </button>
    </>
  );
}

const ruleSwitch = (rule: string) =>
  screen.getByRole("switch", {
    name: `sql-review.standard-rules.rule.${rule}.title`,
  });

const everySwitch = () => screen.getAllByRole("switch");

const findSwitches = () => screen.findAllByRole("switch");

describe("SQLReviewStandardRulesSection", () => {
  beforeEach(() => {
    mocks.permissions = {};
    mocks.fetchPolicy.mockReset();
    mocks.upsertPolicy.mockReset();
    mocks.pushNotification.mockReset();
    seedPolicies({ [WORKSPACE]: reviewRulePolicy([...STANDARD_RULE_TYPES]) });
  });

  test("does not add outer padding around the page section", async () => {
    render(<Harness />);
    await findSwitches();

    const section = screen
      .getByRole("heading", { name: "sql-review.standard-rules.self" })
      .closest('[data-slot="form-section"]');
    expect(getComputedStyle(section!).paddingTop).toBe("0");
    expect(getComputedStyle(section!).paddingBottom).toBe("0");
  });

  test("keeps the version badge in the heading and its action beside it", async () => {
    render(
      <Harness
        titleSuffix={<Badge>V2</Badge>}
        action={<Button>Switch</Button>}
      />
    );
    await findSwitches();

    const heading = screen.getByRole("heading", {
      name: "sql-review.standard-rules.self V2",
    });
    expect(within(heading).getByText("V2")).toBeInTheDocument();

    const action = screen.getByRole("button", { name: "Switch" });
    expect(heading).not.toContainElement(action);
    expect(
      heading.closest('[data-slot="form-section-heading-row"]')
    ).toContainElement(action);
  });

  test("saves the edited rules as the enforced workspace policy", async () => {
    render(<Harness />);
    await findSwitches();
    expect(screen.getByTestId("dirty")).toHaveTextContent("false");

    fireEvent.click(ruleSwitch("disallow-truncate"));
    expect(screen.getByTestId("dirty")).toHaveTextContent("true");

    await act(async () => {
      fireEvent.click(screen.getByText("save"));
    });

    expect(mocks.upsertPolicy).toHaveBeenCalledTimes(1);
    const { parentPath, policy } = mocks.upsertPolicy.mock.calls[0][0];
    expect(parentPath).toBe(WORKSPACE);
    expect(policy.type).toBe(PolicyType.REVIEW_RULE);
    expect(policy.resourceType).toBe(PolicyResourceType.WORKSPACE);
    expect(policy.enforce).toBe(true);
    expect(policy.policy.value.rules).toEqual(
      STANDARD_RULE_TYPES.filter(
        (rule) => rule !== ReviewRuleType.DISALLOW_TRUNCATE
      )
    );
    expect(screen.getByTestId("dirty")).toHaveTextContent("false");
    expect(screen.getByTestId("saved")).toHaveTextContent("true");
    expect(ruleSwitch("disallow-truncate")).toHaveAttribute(
      "aria-checked",
      "false"
    );
    // The page reports the update, once for everything the click saved.
    expect(mocks.pushNotification).not.toHaveBeenCalled();
  });

  test("switching a rule back is not a change, and revert drops the draft", async () => {
    render(<Harness />);
    await findSwitches();

    fireEvent.click(ruleSwitch("require-where"));
    fireEvent.click(ruleSwitch("require-where"));
    expect(screen.getByTestId("dirty")).toHaveTextContent("false");

    fireEvent.click(ruleSwitch("syntax"));
    expect(screen.getByTestId("dirty")).toHaveTextContent("true");
    fireEvent.click(screen.getByText("revert"));
    expect(screen.getByTestId("dirty")).toHaveTextContent("false");
    expect(ruleSwitch("syntax")).toHaveAttribute("aria-checked", "true");
  });

  test("verifies the submitted policy after a lost response without retrying the write", async () => {
    mocks.upsertPolicy.mockImplementationOnce(({ policy }) => {
      seedPolicies({ [WORKSPACE]: policy });
      throw new Error("Lost response");
    });
    render(<Harness />);
    await findSwitches();
    fireEvent.click(ruleSwitch("require-where"));
    await act(async () => {
      fireEvent.click(screen.getByText("save"));
    });
    expect(mocks.upsertPolicy).toHaveBeenCalledTimes(1);
    expect(mocks.fetchPolicy).toHaveBeenLastCalledWith(
      expect.objectContaining({ parentPath: WORKSPACE, refresh: true })
    );
    expect(screen.getByTestId("saved")).toHaveTextContent("true");
  });

  test("keeps the draft when the save fails", async () => {
    mocks.upsertPolicy.mockRejectedValue(new Error("denied"));
    render(<Harness />);
    await findSwitches();

    fireEvent.click(ruleSwitch("require-where"));
    await act(async () => {
      fireEvent.click(screen.getByText("save"));
    });

    expect(screen.getByTestId("dirty")).toHaveTextContent("true");
    expect(screen.getByTestId("saved")).toHaveTextContent("false");
    expect(mocks.pushNotification).not.toHaveBeenCalled();
  });

  test("a policy switched off through the API shows every rule on", async () => {
    seedPolicies({
      [WORKSPACE]: reviewRulePolicy([ReviewRuleType.SYNTAX], false),
    });
    render(<Harness />);

    expect(await findSwitches()).toHaveLength(STANDARD_RULE_TYPES.length);
    for (const control of everySwitch()) {
      expect(control).toHaveAttribute("aria-checked", "true");
    }
    expect(
      screen.getByText("sql-review.standard-rules.running")
    ).toBeInTheDocument();
  });

  test("a policy without SYNTAX shows every rule off", async () => {
    seedPolicies({
      [WORKSPACE]: reviewRulePolicy([ReviewRuleType.REQUIRE_WHERE]),
    });
    render(<Harness />);

    for (const control of await findSwitches()) {
      expect(control).toHaveAttribute("aria-checked", "false");
    }
    expect(
      screen.getByText("sql-review.standard-rules.syntax-off")
    ).toBeInTheDocument();
  });

  test("a failed read shows an error, and retry reads again", async () => {
    seedPolicies({});
    render(<Harness />);

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "sql-review.standard-rules.load-failed"
    );
    expect(screen.queryAllByRole("switch")).toHaveLength(0);

    const retry = screen.getByRole("button", { name: "sql-review.standard-rules.retry" });
    expect(retry.closest('[data-slot="alert-footer"]')).not.toBeNull();
    expect(retry.closest('[data-slot="alert-actions"]')).not.toBeNull();
    expect(retry).toHaveClass("text-xs", "min-h-7", "whitespace-normal", "border-control-border");

    seedPolicies({ [WORKSPACE]: reviewRulePolicy([...STANDARD_RULE_TYPES]) });
    fireEvent.click(
      screen.getByRole("button", { name: "sql-review.standard-rules.retry" })
    );

    expect(await findSwitches()).toHaveLength(STANDARD_RULE_TYPES.length);
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    expect(mocks.fetchPolicy).toHaveBeenLastCalledWith(
      expect.objectContaining({ parentPath: WORKSPACE, refresh: true })
    );
  });

  test("the switches need bb.policies.update", async () => {
    mocks.permissions = { "bb.policies.update": false };
    render(<Harness />);

    for (const control of await findSwitches()) {
      expect(control).toHaveAttribute("data-disabled");
    }
  });

  // Every workspace has a review rule policy row, so a save never creates.
  test("the switches do not need bb.policies.create", async () => {
    mocks.permissions = { "bb.policies.create": false };
    render(<Harness />);

    for (const control of await findSwitches()) {
      expect(control).not.toHaveAttribute("data-disabled");
    }
  });
});
