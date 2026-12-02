import { create } from "@bufbuild/protobuf";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { CatalogTagSetting_SemanticTypeSchema } from "@/types/proto-es/v1/setting_service_pb";
import { SemanticTypeOption, SemanticTypeSelect } from "./SemanticTypeSelect";

const semanticTypes = [
  create(CatalogTagSetting_SemanticTypeSchema, {
    id: "bb.email",
    title: "Email",
    description: "Email address",
  }),
  create(CatalogTagSetting_SemanticTypeSchema, {
    id: "bb.phone",
    title: "Phone",
  }),
  create(CatalogTagSetting_SemanticTypeSchema, {
    id: "employee_id",
    title: "Employee ID",
    description: "Internal employee number",
  }),
];

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({ t: (key: string) => key }),
}));

vi.mock("@/hooks/useSemanticTypes", () => ({
  useSemanticTypes: () => ({ configuredSemanticTypes: [], semanticTypes }),
}));

afterEach(cleanup);

test("shows built-in and configured semantic types with their descriptions", async () => {
  render(
    <SemanticTypeSelect
      value="bb.email"
      onValueChange={vi.fn()}
      aria-label="Semantic type"
    />
  );

  const select = screen.getByLabelText("Semantic type");
  expect(select.textContent).toContain("Email");
  expect(select.textContent).not.toContain("bb.email");

  fireEvent.click(select);

  expect(await screen.findByRole("listbox")).toHaveClass(
    "w-(--anchor-width)"
  );
  expect(await screen.findByText("Email address")).toBeInTheDocument();
  expect(
    screen.getByRole("option", { name: /Employee ID/ })
  ).toHaveTextContent("Internal employee number");
});

test("uses the supplied empty label for a cleared semantic type", () => {
  render(
    <SemanticTypeSelect
      value=""
      emptyLabel="No semantic type"
      onValueChange={vi.fn()}
      aria-label="Semantic type"
    />
  );

  expect(screen.getByLabelText("Semantic type").textContent).toContain(
    "No semantic type"
  );
});

test("forwards field validation to the semantic type combobox", () => {
  render(
    <>
      <SemanticTypeSelect
        value=""
        onValueChange={vi.fn()}
        aria-label="Semantic type"
        aria-invalid
        aria-describedby="semantic-type-error"
      />
      <p id="semantic-type-error">Choose a semantic type</p>
    </>
  );

  expect(screen.getByRole("combobox", { name: "Semantic type" })).toHaveAttribute(
    "aria-invalid",
    "true"
  );
  expect(
    screen.getByRole("combobox", { name: "Semantic type" })
  ).toHaveAccessibleDescription("Choose a semantic type");
});

test.each(["focus", "hover"])(
  "shows a configured semantic description only in the opt-in %s tooltip",
  async (interaction) => {
    const { container } = render(
      <SemanticTypeOption semanticType={semanticTypes[2]} descriptionAsTooltip />
    );
    const description = "Internal employee number";

    expect(container.textContent).toBe("Employee ID");
    expect(screen.queryByText(description)).not.toBeInTheDocument();
    const info = screen.getByRole("button", { name: "common.description" });
    expect(info).not.toHaveAttribute("tabindex", "-1");
    expect(info.querySelector("svg")).toHaveClass("size-3.5");

    if (interaction === "focus") {
      fireEvent.focus(info);
    } else {
      fireEvent.pointerEnter(info, { pointerType: "mouse" });
      fireEvent.mouseEnter(info);
      fireEvent.mouseMove(info);
    }

    expect(await screen.findByText(description)).toBeVisible();
    expect(container.textContent).toBe("Employee ID");
  }
);

test("wraps the full semantic type name in tooltip mode", () => {
  const title = "LongSemanticTypeName".repeat(8);
  render(
    <SemanticTypeOption
      semanticType={create(CatalogTagSetting_SemanticTypeSchema, {
        id: "CUSTOM",
        title,
        description: "Configured semantic type",
      })}
      descriptionAsTooltip
    />
  );

  expect(screen.getByText(title)).toHaveClass("wrap-anywhere");
  expect(screen.getByText(title)).not.toHaveClass("truncate");
});

test("does not show an empty description trigger", () => {
  render(
    <SemanticTypeOption
      semanticType={create(CatalogTagSetting_SemanticTypeSchema, {
        id: "CUSTOM",
        title: "Custom",
      })}
      descriptionAsTooltip
    />
  );

  expect(screen.getByText("Custom")).toBeInTheDocument();
  expect(screen.queryByRole("button")).not.toBeInTheDocument();
});
