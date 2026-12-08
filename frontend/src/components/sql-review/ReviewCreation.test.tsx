import type { ReactElement } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { Engine } from "@/types/proto-es/v1/common_pb";
import {
  SQLReviewRule_Level,
  SQLReviewRule_Type,
} from "@/types/proto-es/v1/review_config_service_pb";
import type { RuleTemplateV2 } from "@/types/sqlReview";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  useUnsavedChangesGuard: vi.fn(),
  upsertReviewPolicy: vi.fn(),
  getOrFetchReviewPolicyByName: vi.fn(),
  hasWorkspacePermissionV2: vi.fn(() => true),
  inputOnChange: vi.fn(),
  resourceIdOnChange: vi.fn(),
  ruleTableProps: [] as unknown[],
  rulesSelectPanelProps: [] as unknown[],
  tabsByEngineProps: [] as unknown[],
  selectTemplate: undefined as ((template: { id: string; ruleList: RuleTemplateV2[] }) => void) | undefined,
}));

let ReviewCreation: typeof import("./ReviewCreation").ReviewCreation;

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({ t: (key: string) => key }),
}));

vi.mock("@/hooks/useUnsavedChangesGuard", () => ({
  useUnsavedChangesGuard: mocks.useUnsavedChangesGuard,
}));

vi.mock("@/app/router", () => ({
  router: {
    push: vi.fn(),
  },
}));

vi.mock("@/stores/sqlReview", () => ({
  useSQLReviewStore: () => ({
    upsertReviewPolicy: mocks.upsertReviewPolicy,
    getOrFetchReviewPolicyByName: mocks.getOrFetchReviewPolicyByName,
  }),
}));

vi.mock("@/stores", () => ({
  pushNotification: vi.fn(),
}));

vi.mock("@/utils", () => ({
  hasWorkspacePermissionV2: mocks.hasWorkspacePermissionV2,
  sqlReviewPolicySlug: () => "review",
}));

vi.mock("@/types", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/types")>();
  return {
    ...actual,
    TEMPLATE_LIST_V2: [
      {
        id: "bb.sql-review.empty",
        ruleList: [],
      },
    ],
  };
});

vi.mock("@/components/ResourceIdField", () => ({
  ResourceIdField: ({
    value,
    onChange,
  }: {
    value: string;
    onChange: (value: string) => void;
  }) => {
    mocks.resourceIdOnChange = vi.fn(onChange);
    return (
      <input
        aria-label="resource-id"
        value={value}
        onChange={(event) => onChange(event.currentTarget.value)}
      />
    );
  },
}));

vi.mock("@/components/ui/button", () => ({
  Button: ({
    children,
    disabled,
    onClick,
  }: {
    children: React.ReactNode;
    disabled?: boolean;
    onClick?: () => void;
  }) => (
    <button disabled={disabled} onClick={onClick}>
      {children}
    </button>
  ),
}));

vi.mock("@/components/ui/input", () => ({
  Input: (props: React.InputHTMLAttributes<HTMLInputElement>) => {
    mocks.inputOnChange = vi.fn(props.onChange);
    return <input {...props} />;
  },
}));

vi.mock("./TemplateSelector", () => ({
  TemplateSelector: ({ onSelectTemplate }: { onSelectTemplate: typeof mocks.selectTemplate }) => {
    mocks.selectTemplate = onSelectTemplate;
    return <div data-testid="template-selector" />;
  },
}));

vi.mock("./TabsByEngine", () => ({
  TabsByEngine: (props: {
    ruleMapByEngine: Map<Engine, Map<SQLReviewRule_Type, RuleTemplateV2>>;
    children: (ruleList: RuleTemplateV2[], engine: Engine) => React.ReactNode;
    selectedEngine?: Engine;
    onSelectedEngineChange?: (engine: Engine) => void;
  }) => {
    mocks.tabsByEngineProps.push(props);
    return (
      <div data-testid="tabs-by-engine">
        {[...props.ruleMapByEngine.entries()].map(([engine, ruleMap]) => (
          <div key={engine}>
            {props.children([...ruleMap.values()], engine)}
          </div>
        ))}
      </div>
    );
  },
}));

vi.mock("./RuleTable", () => ({
  RuleTableWithFilter: (props: unknown) => {
    mocks.ruleTableProps.push(props);
    return <div data-testid="rule-table" />;
  },
}));

vi.mock("./Panels", () => ({
  RulesSelectPanel: (props: unknown) => {
    mocks.rulesSelectPanelProps.push(props);
    return <div data-testid="rules-select-panel" />;
  },
}));

const renderIntoContainer = (element: ReactElement) => {
  const container = document.createElement("div");
  const root = createRoot(container);

  return {
    container,
    render: () =>
      act(() => {
        root.render(element);
      }),
    unmount: () =>
      act(() => {
        root.unmount();
      }),
  };
};

beforeEach(async () => {
  vi.clearAllMocks();
  mocks.ruleTableProps = [];
  mocks.rulesSelectPanelProps = [];
  mocks.tabsByEngineProps = [];
  ({ ReviewCreation } = await import("./ReviewCreation"));
});

const invalidStringArrayRule: RuleTemplateV2 = {
  type: SQLReviewRule_Type.TABLE_DISALLOW_DDL,
  category: "TABLE",
  engine: Engine.MYSQL,
  level: SQLReviewRule_Level.WARNING,
  componentList: [
    {
      key: "list",
      payload: {
        type: "STRING_ARRAY",
        default: [],
        value: [],
      },
    },
  ],
};

const validMySQLRule: RuleTemplateV2 = {
  type: SQLReviewRule_Type.TABLE_REQUIRE_PK,
  category: "TABLE",
  engine: Engine.MYSQL,
  level: SQLReviewRule_Level.WARNING,
  componentList: [],
};

describe("ReviewCreation", () => {
  test("reviews pending template replacement in an ordinary dialog before changing steps", () => {
    const { container, render, unmount } = renderIntoContainer(<ReviewCreation policy={{ id: "reviewConfigs/existing", name: "Existing", enforce: true, resources: [], ruleList: [] }} selectedRuleList={[validMySQLRule]} />);
    render();
    const nativeConfirm = vi.spyOn(window, "confirm").mockReturnValue(false);
    act(() => mocks.selectTemplate?.({ id: "replacement", ruleList: [] }));
    act(() => [...container.querySelectorAll("button")].find((button) => button.textContent === "common.next")?.click());
    const dialog = document.querySelector('[role="dialog"]');
    const nativeCalls = nativeConfirm.mock.calls.length;
    const ruleTables = mocks.ruleTableProps.length;
    act(() => [...dialog?.querySelectorAll("button") ?? []].find((button) => button.textContent === "common.cancel")?.click());
    expect(document.querySelector('[role="dialog"]')).toBeNull();
    expect(container.querySelector('[data-testid="template-selector"]')).not.toBeNull();
    act(() => [...container.querySelectorAll("button")].find((button) => button.textContent === "common.next")?.click());
    act(() => [...document.querySelector('[role="dialog"]')?.querySelectorAll("button") ?? []].find((button) => button.textContent === "common.apply")?.click());
    expect(document.querySelector('[role="dialog"]')).toBeNull();
    expect(container.textContent).toContain("common.no-data");
    unmount();
    nativeConfirm.mockRestore();
    expect(nativeCalls).toBe(0);
    expect(dialog).not.toBeNull();
    expect(ruleTables).toBe(0);
  });
  test("uses shared form fields for basic information", () => {
    const { container, render, unmount } = renderIntoContainer(
      <ReviewCreation selectedRuleList={[]} selectedResources={[]} />
    );

    render();

    expect(
      container.querySelector('[data-slot="form-field-group"]')
    ).toBeTruthy();
    const formField = container.querySelector('[data-slot="form-field"]');
    expect(formField).toBeTruthy();
    expect(formField?.querySelector('[aria-label="resource-id"]')).toBeTruthy();
    expect(formField?.textContent).toContain(
      "sql-review.create.basic-info.display-name"
    );
    expect(formField?.textContent).toContain(
      "sql-review.create.basic-info.display-name-label"
    );
    expect(
      container.querySelector('[data-testid="template-selector"]')
    ).toBeTruthy();

    unmount();
  });

  test("starts from scratch with an empty rule list in create mode", () => {
    const { container, render, unmount } = renderIntoContainer(
      <ReviewCreation selectedRuleList={[]} selectedResources={[]} />
    );

    render();

    act(() => {
      mocks.resourceIdOnChange("custom-policy");
    });
    const nextButton = [...container.querySelectorAll("button")].find(
      (button) => button.textContent === "common.next"
    );
    expect(nextButton).toBeTruthy();

    act(() => {
      nextButton!.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });

    expect(mocks.ruleTableProps).toHaveLength(0);
    expect(container.textContent).toContain("common.no-data");
    expect(container.textContent).toContain("sql-review.add-rules");

    unmount();
  });

  test("guards navigation only after SQL review form changes", () => {
    const { render, unmount } = renderIntoContainer(
      <ReviewCreation selectedRuleList={[]} selectedResources={[]} />
    );

    render();

    expect(mocks.useUnsavedChangesGuard).toHaveBeenLastCalledWith(false);

    act(() => {
      mocks.inputOnChange({
        target: { value: "Custom policy" },
      });
    });

    expect(mocks.useUnsavedChangesGuard).toHaveBeenLastCalledWith(true);

    unmount();
  });

  test("places rule selection beside the finish action in the sticky footer", () => {
    const { container, render, unmount } = renderIntoContainer(
      <ReviewCreation selectedRuleList={[]} selectedResources={[]} />
    );

    render();

    act(() => {
      mocks.resourceIdOnChange("custom-policy");
    });
    const nextButton = [...container.querySelectorAll("button")].find(
      (button) => button.textContent === "common.next"
    );
    expect(nextButton).toBeTruthy();

    act(() => {
      nextButton!.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });

    const stickyFooter = container.querySelector(".sticky.bottom-0");
    expect(stickyFooter?.textContent).toContain(
      "sql-review.add-or-remove-rules"
    );
    expect(stickyFooter?.textContent).toContain("common.create");
    expect(
      stickyFooter?.textContent?.indexOf("sql-review.add-or-remove-rules")
    ).toBeLessThan(stickyFooter?.textContent?.indexOf("common.create") ?? -1);

    unmount();
  });

  test("focuses the invalid rule after validation blocks submit", () => {
    const { container, render, unmount } = renderIntoContainer(
      <ReviewCreation
        policy={{
          id: "reviewConfigs/test",
          enforce: true,
          name: "Test policy",
          resources: [],
          ruleList: [],
        }}
        name="Test policy"
        selectedRuleList={[invalidStringArrayRule]}
        selectedResources={[]}
      />
    );

    render();

    const nextButton = [...container.querySelectorAll("button")].find(
      (button) => button.textContent === "common.next"
    );
    expect(nextButton).toBeTruthy();

    act(() => {
      nextButton!.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });
    const updateButton = [...container.querySelectorAll("button")].find(
      (button) => button.textContent === "common.update"
    );
    expect(updateButton).toBeTruthy();

    act(() => {
      updateButton!.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });

    const lastRuleTableProps = mocks.ruleTableProps.at(-1) as {
      focusRuleKey?: string;
      focusRuleSignal?: number;
    };
    expect(lastRuleTableProps.focusRuleKey).toBe(
      `${Engine.MYSQL}:${SQLReviewRule_Type.TABLE_DISALLOW_DDL}`
    );
    expect(lastRuleTableProps.focusRuleSignal).toBeGreaterThan(0);

    unmount();
  });

  test("opens the rule selection panel on the selected engine", () => {
    const { container, render, unmount } = renderIntoContainer(
      <ReviewCreation
        selectedRuleList={[validMySQLRule]}
        selectedResources={[]}
      />
    );

    render();

    act(() => {
      mocks.resourceIdOnChange("custom-policy");
    });
    const nextButton = [...container.querySelectorAll("button")].find(
      (button) => button.textContent === "common.next"
    );
    expect(nextButton).toBeTruthy();

    act(() => {
      nextButton!.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });

    const mainTabsProps = mocks.tabsByEngineProps.at(-1) as {
      onSelectedEngineChange?: (engine: Engine) => void;
    };
    expect(mainTabsProps.onSelectedEngineChange).toBeTruthy();

    act(() => {
      mainTabsProps.onSelectedEngineChange?.(Engine.POSTGRES);
    });

    const addRulesButton = [...container.querySelectorAll("button")].find(
      (button) => button.textContent === "sql-review.add-or-remove-rules"
    );
    expect(addRulesButton).toBeTruthy();

    act(() => {
      addRulesButton!.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });

    const panelProps = mocks.rulesSelectPanelProps.at(-1) as {
      selectedEngine?: Engine;
    };
    expect(panelProps.selectedEngine).toBe(Engine.POSTGRES);

    unmount();
  });

  test("keeps the rule selection panel engine independent from editor tab resets", () => {
    const { container, render, unmount } = renderIntoContainer(
      <ReviewCreation
        selectedRuleList={[validMySQLRule]}
        selectedResources={[]}
      />
    );

    render();

    act(() => {
      mocks.resourceIdOnChange("custom-policy");
    });
    const nextButton = [...container.querySelectorAll("button")].find(
      (button) => button.textContent === "common.next"
    );
    expect(nextButton).toBeTruthy();

    act(() => {
      nextButton!.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });

    const addRulesButton = [...container.querySelectorAll("button")].find(
      (button) => button.textContent === "sql-review.add-or-remove-rules"
    );
    expect(addRulesButton).toBeTruthy();

    act(() => {
      addRulesButton!.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });

    const panelProps = mocks.rulesSelectPanelProps.at(-1) as {
      onSelectedEngineChange?: (engine: Engine) => void;
      selectedEngine?: Engine;
    };
    act(() => {
      panelProps.onSelectedEngineChange?.(Engine.POSTGRES);
    });

    const mainTabsProps = mocks.tabsByEngineProps.at(-1) as {
      onSelectedEngineChange?: (engine: Engine) => void;
    };
    act(() => {
      mainTabsProps.onSelectedEngineChange?.(Engine.MYSQL);
    });

    const latestPanelProps = mocks.rulesSelectPanelProps.at(-1) as {
      selectedEngine?: Engine;
    };
    expect(latestPanelProps.selectedEngine).toBe(Engine.POSTGRES);

    unmount();
  });
});
