import { create } from "@bufbuild/protobuf";
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
} from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import {
  getLevelTag,
  getSemanticTypeTag,
  withLevelTag,
} from "@/lib/sensitive-data/catalogTags";
import {
  type ColumnCatalog,
  ColumnCatalogSchema,
} from "@/types/proto-es/v1/database_catalog_service_pb";
import {
  DatabaseMetadataSchema,
  DatabaseSchema$,
} from "@/types/proto-es/v1/database_service_pb";
import {
  CatalogTagSetting_LevelSchema,
  CatalogTagSetting_SemanticTypeSchema,
} from "@/types/proto-es/v1/setting_service_pb";
import { MarkSensitiveDataSheet } from "./MarkSensitiveDataSheet";

const mocks = vi.hoisted(() => ({
  metadata: { schemas: [] } as unknown,
  updateColumnCatalog: vi.fn(
    async (_: {
      columnCatalog: (current: ColumnCatalog) => Partial<ColumnCatalog>;
    }) => {}
  ),
  levels: [] as unknown[],
}));

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({ t: (key: string) => key }),
}));

vi.mock("@/hooks/useAppDatabaseMetadata", () => ({
  useAppDatabaseMetadata: () => mocks.metadata,
}));

vi.mock("@/lib/column-data-table/utils", () => ({
  updateColumnCatalog: mocks.updateColumnCatalog,
}));

vi.mock("@/hooks/useCatalogTags", () => ({
  useCatalogTags: () => ({ levels: mocks.levels, semanticTypes: [] }),
}));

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
  mocks.levels = [
    create(CatalogTagSetting_LevelSchema, { level: 1, title: "Public" }),
    create(CatalogTagSetting_LevelSchema, { level: 2, title: "Internal" }),
  ];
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
    columnCatalog: expect.any(Function),
    notification: "common.updated",
  });
  const { columnCatalog } = mocks.updateColumnCatalog.mock.calls[0][0];
  const updated = columnCatalog(
    create(ColumnCatalogSchema, { name: "email", tags: withLevelTag({}, 2) })
  );
  expect(getSemanticTypeTag(updated.tags)).toBe("bb.sensitive");
  expect(getLevelTag(updated.tags)).toBe(2);
});

test("attaches a level without a semantic type", async () => {
  mocks.metadata = create(DatabaseMetadataSchema, {
    schemas: [
      {
        name: "public",
        tables: [{ name: "customers", columns: [{ name: "email" }] }],
      },
    ],
  });
  render(<MarkSensitiveDataSheet {...props} />);
  await selectOption("common.table", "customers");
  await selectOption("settings.sensitive-data.columns-to-mask", "email");
  fireEvent.keyDown(screen.getByRole("option", { name: "email" }), {
    key: "Escape",
  });
  await selectOption(
    "settings.sensitive-data.semantic-types.table.semantic-type",
    "database.catalog-tags.none"
  );
  const apply = screen.getByRole("button", {
    name: "settings.sensitive-data.apply-masking",
  });
  expect(apply).toBeDisabled();
  expect(screen.getByRole("alert").textContent).toBe(
    "settings.sensitive-data.semantic-type-or-level-required"
  );
  await selectOption("database.catalog-tags.level", "2 (Internal)");
  expect(screen.queryByRole("alert")).toBeNull();
  fireEvent.click(apply);

  const { columnCatalog } = mocks.updateColumnCatalog.mock.calls[0][0];
  const updated = columnCatalog(create(ColumnCatalogSchema, { name: "email" }));
  expect(getSemanticTypeTag(updated.tags)).toBe("");
  expect(getLevelTag(updated.tags)).toBe(2);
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

test("lists the semantic types with their titles", async () => {
  render(
    <MarkSensitiveDataSheet
      {...props}
      semanticTypeList={[
        create(CatalogTagSetting_SemanticTypeSchema, {
          id: "bb.sensitive",
          title: "Sensitive",
        }),
        create(CatalogTagSetting_SemanticTypeSchema, {
          id: "employee_id",
          title: "Employee ID",
          description: "Internal employee number",
        }),
      ]}
    />
  );

  const select = screen.getByLabelText(
    "settings.sensitive-data.semantic-types.table.semantic-type"
  );
  expect(select.textContent).toContain("Sensitive");
  expect(select.textContent).not.toContain("bb.sensitive");

  fireEvent.click(select);
  const option = await screen.findByRole("option", { name: /Employee ID/ });
  expect(option.textContent).toContain("Internal employee number");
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

function setCustomersEmailMetadata() {
  mocks.metadata = create(DatabaseMetadataSchema, {
    schemas: [
      {
        name: "public",
        tables: [{ name: "customers", columns: [{ name: "email" }] }],
      },
    ],
  });
}

test("keeps the sheet open with the error when saving fails", async () => {
  setCustomersEmailMetadata();
  let rejectSave: (error: Error) => void = () => {};
  mocks.updateColumnCatalog.mockImplementationOnce(
    () =>
      new Promise<void>((_, reject) => {
        rejectSave = reject;
      })
  );
  const onOpenChange = vi.fn();
  render(<MarkSensitiveDataSheet {...props} onOpenChange={onOpenChange} />);
  await selectOption("common.table", "customers");
  await selectOption("settings.sensitive-data.columns-to-mask", "email");
  fireEvent.keyDown(screen.getByRole("option", { name: "email" }), {
    key: "Escape",
  });
  fireEvent.click(
    screen.getByRole("button", {
      name: "settings.sensitive-data.apply-masking",
    })
  );

  expect(screen.getByRole("button", { name: "common.cancel" })).toBeDisabled();
  expect(
    screen.getByRole("button", {
      name: "settings.sensitive-data.apply-masking",
    })
  ).toBeDisabled();

  await act(async () => {
    rejectSave(new Error("permission denied"));
  });

  expect(screen.getByText("permission denied")).toBeInTheDocument();
  expect(onOpenChange).not.toHaveBeenCalled();
  expect(
    screen.getByRole("button", { name: "common.cancel" })
  ).not.toBeDisabled();
});
