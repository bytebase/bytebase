import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, test, vi } from "vitest";
import { SemanticTypeSheet } from "./SemanticTypeSheet";

vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));

afterEach(cleanup);

const renderSheet = (onSave = vi.fn(async () => {})) => {
  render(
    <SemanticTypeSheet
      open
      semanticType={undefined}
      otherIds={["bb.email"]}
      onClose={() => {}}
      onSave={onSave}
    />
  );
  return { onSave };
};

describe("SemanticTypeSheet", () => {
  test("shows a field's error only after the field is left", () => {
    renderSheet();
    expect(
      screen.getByText("settings.catalog-tags.semantic-types.sheet-description")
    ).toBeInTheDocument();
    const id = screen.getByLabelText("common.id");
    expect(id).toHaveAttribute("spellcheck", "false");
    fireEvent.change(id, { target: { value: "bb" } });
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    fireEvent.change(id, { target: { value: "bb.email" } });
    fireEvent.blur(id);
    expect(id).toHaveAttribute("aria-invalid", "true");
    expect(id).toHaveAccessibleDescription(
      "settings.catalog-tags.error.id-reserved"
    );
    expect(
      screen.getByLabelText("settings.sensitive-data.semantic-types.table.title")
    ).not.toHaveAttribute("aria-invalid", "true");
  });

  test("submits on Enter", async () => {
    const { onSave } = renderSheet();
    fireEvent.change(screen.getByLabelText("common.id"), {
      target: { value: "badge_number" },
    });
    const title = screen.getByLabelText(
      "settings.sensitive-data.semantic-types.table.title"
    );
    fireEvent.change(title, { target: { value: "Badge number" } });
    fireEvent.submit(title.closest("form")!);
    await vi.waitFor(() =>
      expect(onSave).toHaveBeenCalledWith({
        id: "badge_number",
        title: "Badge number",
        description: "",
        icon: "",
      })
    );
  });

  test("clears the image error once an emoji is typed", () => {
    renderSheet();
    const upload = screen.getByLabelText("settings.catalog-tags.upload-image", {
      selector: "input",
    });
    fireEvent.change(upload, {
      target: {
        files: [new File([new Uint8Array(2 * 1024 * 1024 + 1)], "big.png")],
      },
    });
    expect(
      screen.getByText("settings.catalog-tags.error.image-too-large")
    ).toBeInTheDocument();
    fireEvent.change(
      screen.getByLabelText("settings.sensitive-data.semantic-types.table.icon"),
      { target: { value: "🪪" } }
    );
    expect(
      screen.queryByText("settings.catalog-tags.error.image-too-large")
    ).not.toBeInTheDocument();
  });
});
