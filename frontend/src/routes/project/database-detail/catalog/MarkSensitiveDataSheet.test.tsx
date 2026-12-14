import { create } from "@bufbuild/protobuf";
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { ExprSchema } from "@/types/proto-es/google/type/expr_pb";
import {
  DatabaseMetadataSchema,
  DatabaseSchema$,
} from "@/types/proto-es/v1/database_service_pb";
import {
  MaskingRulePolicy_MaskingRuleSchema,
  MaskingRulePolicySchema,
  PolicySchema,
  PolicyType,
} from "@/types/proto-es/v1/org_policy_service_pb";
import {
  AlgorithmSchema,
  SemanticTypeSetting_SemanticTypeSchema,
} from "@/types/proto-es/v1/setting_service_pb";
import { getSemanticTemplateList } from "@/types/semanticTypes";
import { MarkSensitiveDataSheet } from "./MarkSensitiveDataSheet";

const mocks = vi.hoisted(() => ({
  metadata: { schemas: [] } as unknown,
  updateColumnCatalog: vi.fn(async () => {}),
  canReadMaskingPolicy: true,
  cachedPolicy: undefined as unknown,
  fetchPolicyByParentAndType: vi.fn(async () => undefined as unknown),
}));

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({
    t: (key: string, options?: { effect?: string }) =>
      options?.effect ? `${key}: ${options.effect}` : key,
  }),
}));

vi.mock("@/hooks/useAppDatabaseMetadata", () => ({
  useAppDatabaseMetadata: () => mocks.metadata,
}));

vi.mock("@/lib/column-data-table/utils", () => ({
  updateColumnCatalog: mocks.updateColumnCatalog,
}));

vi.mock("@/stores/app", () => {
  const getState = () => ({
    workspaceResourceName: () => "workspaces/default",
    getPolicyByParentAndType: () => mocks.cachedPolicy,
    fetchPolicyByParentAndType: mocks.fetchPolicyByParentAndType,
    getSettingByName: () => undefined,
  });
  return {
    useAppStore: Object.assign(
      (selector?: (s: ReturnType<typeof getState>) => unknown) =>
        selector ? selector(getState()) : getState(),
      { getState }
    ),
  };
});

vi.mock("@/utils", () => ({
  hasWorkspacePermissionV2: () => mocks.canReadMaskingPolicy,
}));

vi.mock("@/app/router", () => ({
  router: {
    resolve: (to: { name?: string } | string) => ({
      href:
        typeof to === "string"
          ? to
          : to.name === "workspace.global-masking"
            ? "/global-masking"
            : "/",
    }),
    push: vi.fn(),
  },
}));

const migratedPolicy = create(PolicySchema, {
  name: "workspaces/default/policies/masking_rule",
  type: PolicyType.MASKING_RULE,
  policy: {
    case: "maskingRulePolicy",
    value: create(MaskingRulePolicySchema, {
      rules: [
        create(MaskingRulePolicy_MaskingRuleSchema, {
          id: "bb-default-semantic-type",
          condition: create(ExprSchema, {
            expression: 'resource.semantic_type != ""',
          }),
        }),
      ],
    }),
  },
});

const unmigratedPolicy = create(PolicySchema, {
  name: "workspaces/default/policies/masking_rule",
  type: PolicyType.MASKING_RULE,
  policy: {
    case: "maskingRulePolicy",
    value: create(MaskingRulePolicySchema, {
      rules: [
        create(MaskingRulePolicy_MaskingRuleSchema, {
          id: "legacy-col-rule",
          semanticType: "bb.default",
          condition: create(ExprSchema, {
            expression: 'resource.column_name == "ssn"',
          }),
        }),
      ],
    }),
  },
});

const props = {
  database: create(DatabaseSchema$, {
    name: "instances/instance/databases/database",
  }),
  open: true,
  semanticTypeList: [],
  onOpenChange: vi.fn(),
};

beforeEach(() => {
  vi.clearAllMocks();
  mocks.canReadMaskingPolicy = true;
  mocks.cachedPolicy = migratedPolicy;
  mocks.fetchPolicyByParentAndType.mockResolvedValue(migratedPolicy);
  mocks.metadata = create(DatabaseMetadataSchema, {
    schemas: [{ name: "public" }, { name: "private" }],
  });
});

afterEach(cleanup);

async function selectOption(label: string, name: string) {
  fireEvent.click(screen.getByLabelText(label));
  const option = await screen.findByRole("option", { name });
  fireEvent.pointerDown(option, { pointerType: "mouse" });
  fireEvent.click(option);
}

test("applies the semantic type to multiple selected columns in one save", async () => {
  mocks.metadata = create(DatabaseMetadataSchema, {
    schemas: [
      {
        name: "public",
        tables: [
          {
            name: "customers",
            columns: [{ name: "email" }, { name: "phone" }],
          },
        ],
      },
    ],
  });
  render(<MarkSensitiveDataSheet {...props} />);
  await selectOption("common.table", "customers");
  await selectOption("settings.sensitive-data.columns-to-mask", "email");
  const phone = await screen.findByRole("option", { name: "phone" });
  fireEvent.pointerDown(phone, { pointerType: "mouse" });
  fireEvent.click(phone);
  expect(screen.getByRole("option", { name: "email" })).toHaveAttribute(
    "aria-selected",
    "true"
  );
  expect(phone).toHaveAttribute("aria-selected", "true");
  fireEvent.keyDown(phone, { key: "Escape" });
  fireEvent.click(
    screen.getByRole("button", {
      name: "settings.sensitive-data.apply-masking",
    })
  );
  expect(mocks.updateColumnCatalog).toHaveBeenCalledExactlyOnceWith({
    database: props.database.name,
    schema: "public",
    table: "customers",
    column: ["email", "phone"],
    columnCatalog: { semanticType: "bb.sensitive" },
    notification: "common.updated",
  });
});

test("clears selected columns when switching tables", async () => {
  mocks.metadata = create(DatabaseMetadataSchema, {
    schemas: [
      {
        name: "public",
        tables: [
          { name: "customers", columns: [{ name: "email" }] },
          { name: "orders", columns: [{ name: "id" }] },
        ],
      },
    ],
  });
  render(<MarkSensitiveDataSheet {...props} />);
  await selectOption("common.table", "customers");
  await selectOption("settings.sensitive-data.columns-to-mask", "email");
  fireEvent.keyDown(
    screen.getByLabelText("settings.sensitive-data.columns-to-mask"),
    { key: "Escape" }
  );
  await selectOption("common.table", "orders");
  expect(
    screen.getByLabelText("settings.sensitive-data.columns-to-mask")
      .textContent
  ).toBe("common.select");
  expect(
    screen.getByRole("button", {
      name: "settings.sensitive-data.apply-masking",
    })
  ).toBeDisabled();
});

test("defaults to the first schema without selecting a table or column", () => {
  render(<MarkSensitiveDataSheet {...props} />);

  expect(screen.getByLabelText("common.schema").textContent).toBe("public");
  expect(screen.getByLabelText("common.table").hasAttribute("disabled")).toBe(
    false
  );
  expect(screen.getByLabelText("common.table").textContent).toBe("common.select");
  expect(
    screen.getByLabelText("settings.sensitive-data.columns-to-mask")
  ).toHaveAttribute("aria-disabled", "true");
});

test("describes the masking task with outcome-specific labels", () => {
  render(<MarkSensitiveDataSheet {...props} />);

  expect(
    screen.getByText("settings.sensitive-data.mark-sensitive-data-description")
  ).toBeTruthy();
  expect(
    screen.getByLabelText("settings.sensitive-data.columns-to-mask")
  ).toBeTruthy();
  expect(
    screen.getByText("settings.sensitive-data.semantic-type-description")
  ).toBeTruthy();
  expect(
    screen.getByRole("button", {
      name: "settings.sensitive-data.apply-masking",
    })
  ).toBeTruthy();
});

test("renders the semantic type title and explains a custom masking effect", async () => {
  const semanticType = create(SemanticTypeSetting_SemanticTypeSchema, {
    id: "email",
    title: "Email",
    algorithm: create(AlgorithmSchema, {
      mask: {
        case: "fullMask",
        value: { substitution: "*" },
      },
    }),
  });
  render(
    <MarkSensitiveDataSheet
      {...props}
      semanticTypeList={[
        ...getSemanticTemplateList(((key: string) => key) as never),
        semanticType,
      ]}
    />
  );

  const select = screen.getByLabelText(
    "settings.sensitive-data.semantic-types.table.semantic-type"
  );
  expect(select.textContent).toContain(
    "dynamic.settings.sensitive-data.semantic-types.template.bb-sensitive.title"
  );
  expect(select.textContent).not.toContain("bb.sensitive");

  fireEvent.click(select);
  const option = await screen.findByRole("option", { name: /Email/ });
  expect(option.textContent).toContain(
    "settings.sensitive-data.semantic-types.masking-effect"
  );
  expect(option.textContent).toContain(
    "settings.sensitive-data.algorithms.full-mask.self"
  );
});

test("explains the masking effect for built-in semantic types", async () => {
  const semanticTypeList = getSemanticTemplateList(
    ((key: string) => key) as never
  );
  render(
    <MarkSensitiveDataSheet
      {...props}
      semanticTypeList={semanticTypeList}
    />
  );

  const select = screen.getByLabelText(
    "settings.sensitive-data.semantic-types.table.semantic-type"
  );
  fireEvent.click(select);

  const emailOption = await screen.findByRole("option", {
    name: /dynamic\.settings\.sensitive-data\.semantic-types\.template\.bb-email\.title/,
  });
  expect(emailOption.textContent).toContain(
    "dynamic.settings.sensitive-data.semantic-types.template.bb-email.description"
  );
  const sensitiveOption = await screen.findByRole("option", {
    name: /dynamic\.settings\.sensitive-data\.semantic-types\.template\.bb-sensitive\.title/,
  });
  const sensitiveDescription = screen.getByText(
    "dynamic.settings.sensitive-data.semantic-types.template.bb-sensitive.description"
  );
  expect(sensitiveDescription).toHaveClass("whitespace-normal");
  expect(sensitiveOption).toContainElement(sensitiveDescription);
  expect(
    screen.queryByRole("option", {
      name: /bb-default\.title/,
    })
  ).not.toBeInTheDocument();
});

test("defaults when metadata arrives and preserves a manual selection until reopened", async () => {
  mocks.metadata = create(DatabaseMetadataSchema);
  const view = render(<MarkSensitiveDataSheet {...props} />);
  expect(screen.getByLabelText("common.table").hasAttribute("disabled")).toBe(
    true
  );

  mocks.metadata = create(DatabaseMetadataSchema, {
    schemas: [{ name: "public" }, { name: "private" }],
  });
  view.rerender(<MarkSensitiveDataSheet {...props} />);
  expect(screen.getByLabelText("common.schema").textContent).toBe("public");

  fireEvent.click(screen.getByLabelText("common.schema"));
  const option = await screen.findByRole("option", { name: "private" });
  fireEvent.pointerDown(option, { pointerType: "mouse" });
  fireEvent.click(option);
  view.rerender(<MarkSensitiveDataSheet {...props} />);
  expect(screen.getByLabelText("common.schema").textContent).toBe("private");

  view.rerender(<MarkSensitiveDataSheet {...props} open={false} />);
  view.rerender(<MarkSensitiveDataSheet {...props} />);
  expect(screen.getByLabelText("common.schema").textContent).toBe("public");
});

test("defaults to bb.default in upgraded workspaces without semantic_type rules and warns on algorithm-free types", async () => {
  mocks.cachedPolicy = undefined;
  mocks.fetchPolicyByParentAndType.mockResolvedValue(unmigratedPolicy);
  mocks.metadata = create(DatabaseMetadataSchema, {
    schemas: [
      {
        name: "public",
        tables: [{ name: "customers", columns: [{ name: "email" }] }],
      },
    ],
  });

  render(<MarkSensitiveDataSheet {...props} />);

  const semanticSelect = screen.getByLabelText(
    "settings.sensitive-data.semantic-types.table.semantic-type"
  );
  await waitFor(() =>
    expect(semanticSelect.textContent).toContain(
      "dynamic.settings.sensitive-data.semantic-types.template.bb-default.title"
    )
  );
  expect(screen.queryByRole("alert")).not.toBeInTheDocument();

  // Switching to an algorithm-free semantic type shows the unmasked warning and Global Masking link.
  fireEvent.click(semanticSelect);
  const emailOption = await screen.findByRole("option", {
    name: /dynamic\.settings\.sensitive-data\.semantic-types\.template\.bb-email\.title/,
  });
  fireEvent.pointerDown(emailOption, { pointerType: "mouse" });
  fireEvent.click(emailOption);

  const alert = await screen.findByRole("alert");
  expect(alert).toHaveTextContent(
    "settings.sensitive-data.unmasked-semantic-type-warning"
  );
  const link = screen.getByRole("link", {
    name: "settings.sensitive-data.open-global-masking-rules",
  });
  expect(link).toHaveAttribute("href", "/global-masking");
  expect(link.closest('[data-slot="alert-footer"]')).not.toBeNull();
  expect(link).toHaveClass("text-xs", "min-h-7", "whitespace-normal", "border", "border-control-border", "bg-background", "text-control");

  // Switching to bb.sensitive also keeps the warning visible, and bb.default stays selectable.
  fireEvent.click(semanticSelect);
  expect(
    await screen.findByRole("option", {
      name: /dynamic\.settings\.sensitive-data\.semantic-types\.template\.bb-default\.title/,
    })
  ).toBeInTheDocument();
  const sensitiveOption = screen.getByRole("option", {
    name: /dynamic\.settings\.sensitive-data\.semantic-types\.template\.bb-sensitive\.title/,
  });
  fireEvent.pointerDown(sensitiveOption, { pointerType: "mouse" });
  fireEvent.click(sensitiveOption);
  expect(screen.getByRole("alert")).toHaveTextContent(
    "settings.sensitive-data.unmasked-semantic-type-warning"
  );

  // Switching back to bb.default clears the warning and saves bb.default.
  fireEvent.click(semanticSelect);
  const defaultOption = await screen.findByRole("option", {
    name: /dynamic\.settings\.sensitive-data\.semantic-types\.template\.bb-default\.title/,
  });
  fireEvent.pointerDown(defaultOption, { pointerType: "mouse" });
  fireEvent.click(defaultOption);
  expect(screen.queryByRole("alert")).not.toBeInTheDocument();

  await selectOption("common.table", "customers");
  await selectOption("settings.sensitive-data.columns-to-mask", "email");
  fireEvent.keyDown(
    screen.getByLabelText("settings.sensitive-data.columns-to-mask"),
    { key: "Escape" }
  );
  fireEvent.click(
    screen.getByRole("button", {
      name: "settings.sensitive-data.apply-masking",
    })
  );
  expect(mocks.updateColumnCatalog).toHaveBeenCalledExactlyOnceWith({
    database: props.database.name,
    schema: "public",
    table: "customers",
    column: ["email"],
    columnCatalog: { semanticType: "bb.default" },
    notification: "common.updated",
  });
});

test("treats a missing (null / 404) masking rule policy as unmigrated and hides warning for algorithm-backed custom types", async () => {
  mocks.cachedPolicy = undefined;
  mocks.fetchPolicyByParentAndType.mockResolvedValue(null);
  const customWithAlgo = create(SemanticTypeSetting_SemanticTypeSchema, {
    id: "custom.masked",
    title: "Custom Masked",
    algorithm: create(AlgorithmSchema, {
      mask: { case: "fullMask", value: { substitution: "***" } },
    }),
  });

  render(
    <MarkSensitiveDataSheet
      {...props}
      semanticTypeList={[customWithAlgo]}
    />
  );

  const semanticSelect = screen.getByLabelText(
    "settings.sensitive-data.semantic-types.table.semantic-type"
  );
  await waitFor(() =>
    expect(semanticSelect.textContent).toContain(
      "dynamic.settings.sensitive-data.semantic-types.template.bb-default.title"
    )
  );

  fireEvent.click(semanticSelect);
  const customOption = await screen.findByRole("option", {
    name: /Custom Masked/,
  });
  fireEvent.pointerDown(customOption, { pointerType: "mouse" });
  fireEvent.click(customOption);
  expect(screen.queryByRole("alert")).not.toBeInTheDocument();
});

test("defaults to bb.sensitive with no warning in migrated workspaces and handles missing permission gracefully", async () => {
  render(<MarkSensitiveDataSheet {...props} />);
  const semanticSelect = screen.getByLabelText(
    "settings.sensitive-data.semantic-types.table.semantic-type"
  );
  expect(semanticSelect.textContent).toContain(
    "dynamic.settings.sensitive-data.semantic-types.template.bb-sensitive.title"
  );
  expect(screen.queryByRole("alert")).not.toBeInTheDocument();

  cleanup();
  mocks.canReadMaskingPolicy = false;
  mocks.cachedPolicy = undefined;
  mocks.fetchPolicyByParentAndType.mockClear();

  render(<MarkSensitiveDataSheet {...props} />);
  expect(mocks.fetchPolicyByParentAndType).not.toHaveBeenCalled();
  expect(
    screen.getByLabelText(
      "settings.sensitive-data.semantic-types.table.semantic-type"
    ).textContent
  ).toContain(
    "dynamic.settings.sensitive-data.semantic-types.template.bb-sensitive.title"
  );
  expect(screen.queryByRole("alert")).not.toBeInTheDocument();
});
