import { create } from "@bufbuild/protobuf";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import {
  Algorithm_FullMaskSchema,
  AlgorithmSchema,
  type SemanticTypeSetting_SemanticType,
  SemanticTypeSetting_SemanticTypeSchema,
} from "@/types/proto-es/v1/setting_service_pb";
import { SemanticTypeEditSheet } from "./SemanticTypeEditSheet";

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({ t: (key: string) => key }),
}));

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

function makeItem(
  overrides: Partial<SemanticTypeSetting_SemanticType> = {}
): SemanticTypeSetting_SemanticType {
  return create(SemanticTypeSetting_SemanticTypeSchema, {
    id: "custom-1",
    title: "",
    description: "",
    icon: "",
    ...overrides,
  });
}

describe("SemanticTypeEditSheet", () => {
  it("validates empty Title inline, clears on edit, and submits on Enter", () => {
    const onConfirm = vi.fn();
    const onDismiss = vi.fn();
    const onDirtyChange = vi.fn();

    render(
      <SemanticTypeEditSheet
        open
        mode="CREATE"
        item={makeItem({ id: "new-id" })}
        submitting={false}
        onConfirm={onConfirm}
        onDismiss={onDismiss}
        onDirtyChange={onDirtyChange}
      />
    );

    expect(
      screen.getByText("settings.sensitive-data.semantic-types.create-title")
    ).toBeInTheDocument();
    // Create mode omits the raw generated UUID.
    expect(screen.queryByText("new-id")).not.toBeInTheDocument();

    const titleInput = screen.getByLabelText(
      "settings.sensitive-data.semantic-types.table.title"
    );
    expect(titleInput).toHaveFocus();

    // Submitting blank shows FormError wired to the Title input.
    fireEvent.click(screen.getByRole("button", { name: "common.create" }));
    const error = screen.getByRole("alert");
    expect(error).toHaveTextContent(
      "settings.sensitive-data.semantic-types.error.title-required"
    );
    expect(titleInput).toHaveAttribute("aria-invalid", "true");
    expect(titleInput).toHaveAttribute("aria-describedby", error.id);
    expect(onConfirm).not.toHaveBeenCalled();
    expect(
      screen.getByRole("button", { name: "common.create" })
    ).toBeDisabled();

    // Typing clears the error immediately ("reward early, punish late").
    fireEvent.change(titleInput, { target: { value: "  Employee ID  " } });
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "common.create" })
    ).not.toBeDisabled();

    const descInput = screen.getByLabelText(
      "settings.sensitive-data.semantic-types.table.description"
    );
    fireEvent.change(descInput, { target: { value: "Internal staff ID" } });

    fireEvent.submit(titleInput.closest("form")!);
    expect(onConfirm).toHaveBeenCalledTimes(1);
    const saved = onConfirm.mock.calls[0][0] as SemanticTypeSetting_SemanticType;
    expect(saved.id).toBe("new-id");
    expect(saved.title).toBe("Employee ID");
    expect(saved.description).toBe("Internal staff ID");
    expect(saved.algorithm).toBeUndefined();
  });

  it("repopulates fields when switching edited entities and gates Save on dirty state", () => {
    const onConfirm = vi.fn();
    const onDismiss = vi.fn();
    const onDirtyChange = vi.fn();

    const itemA = makeItem({
      id: "type-a",
      title: "Type A",
      description: "First",
    });
    const itemB = makeItem({
      id: "type-b",
      title: "Type B",
      description: "Second",
    });

    const { rerender } = render(
      <SemanticTypeEditSheet
        open
        mode="EDIT"
        item={itemA}
        submitting={false}
        onConfirm={onConfirm}
        onDismiss={onDismiss}
        onDirtyChange={onDirtyChange}
      />
    );

    expect(screen.getByText("type-a")).toBeInTheDocument();
    expect(
      screen.getByLabelText(
        "settings.sensitive-data.semantic-types.table.title"
      )
    ).toHaveValue("Type A");
    expect(screen.getByRole("button", { name: "common.save" })).toBeDisabled();
    expect(onDirtyChange).toHaveBeenLastCalledWith(false);

    rerender(
      <SemanticTypeEditSheet
        open
        mode="EDIT"
        item={itemB}
        submitting={false}
        onConfirm={onConfirm}
        onDismiss={onDismiss}
        onDirtyChange={onDirtyChange}
      />
    );

    expect(screen.getByText("type-b")).toBeInTheDocument();
    const titleInput = screen.getByLabelText(
      "settings.sensitive-data.semantic-types.table.title"
    );
    expect(titleInput).toHaveValue("Type B");
    expect(screen.getByRole("button", { name: "common.save" })).toBeDisabled();

    fireEvent.change(titleInput, { target: { value: "Type B Updated" } });
    expect(onDirtyChange).toHaveBeenLastCalledWith(true);
    expect(
      screen.getByRole("button", { name: "common.save" })
    ).not.toBeDisabled();
  });

  it("supports inline editing and reversible removal of a legacy fallback algorithm", () => {
    const onConfirm = vi.fn();
    const legacy = makeItem({
      id: "legacy-1",
      title: "Legacy",
      algorithm: create(AlgorithmSchema, {
        mask: {
          case: "fullMask",
          value: create(Algorithm_FullMaskSchema, { substitution: "******" }),
        },
      }),
    });

    render(
      <SemanticTypeEditSheet
        open
        mode="EDIT"
        item={legacy}
        submitting={false}
        onConfirm={onConfirm}
        onDismiss={vi.fn()}
        onDirtyChange={vi.fn()}
      />
    );

    expect(
      screen.getByText(
        "settings.sensitive-data.semantic-types.legacy-fallback-algorithm"
      )
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "common.save" })).toBeDisabled();

    fireEvent.click(
      screen.getByRole("button", {
        name: "settings.sensitive-data.semantic-types.remove-fallback-algorithm",
      })
    );
    expect(
      screen.getByText("settings.sensitive-data.semantic-types.managed-by-rules")
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "common.save" })
    ).not.toBeDisabled();

    // Keeping it again restores the clean state.
    fireEvent.click(
      screen.getByRole("button", {
        name: "settings.sensitive-data.semantic-types.keep-fallback-algorithm",
      })
    );
    expect(screen.getByRole("button", { name: "common.save" })).toBeDisabled();

    // Remove and save persists algorithm: undefined.
    fireEvent.click(
      screen.getByRole("button", {
        name: "settings.sensitive-data.semantic-types.remove-fallback-algorithm",
      })
    );
    fireEvent.click(screen.getByRole("button", { name: "common.save" }));
    expect(onConfirm).toHaveBeenCalledTimes(1);
    expect(
      (onConfirm.mock.calls[0][0] as SemanticTypeSetting_SemanticType).algorithm
    ).toBeUndefined();
  });

  it("validates icon size limit and lets the user upload and remove an icon inline", () => {
    const onConfirm = vi.fn();
    render(
      <SemanticTypeEditSheet
        open
        mode="CREATE"
        item={makeItem({ id: "icon-test" })}
        submitting={false}
        onConfirm={onConfirm}
        onDismiss={vi.fn()}
        onDirtyChange={vi.fn()}
      />
    );

    const fileInput = screen.getByLabelText("common.upload") as HTMLInputElement;
    const oversized = new File(["x"], "huge.png", { type: "image/png" });
    Object.defineProperty(oversized, "size", { value: 3 * 1024 * 1024 });
    fireEvent.change(fileInput, { target: { files: [oversized] } });

    const error = screen.getByRole("alert");
    expect(error).toHaveTextContent(
      "settings.sensitive-data.semantic-types.error.icon-too-large"
    );
    expect(fileInput).toHaveAttribute("aria-invalid", "true");
    expect(fileInput).toHaveAttribute("aria-describedby", error.id);

    const iconData = "data:image/png;base64,eA==";
    vi.spyOn(FileReader.prototype, "readAsDataURL").mockImplementation(
      function (this: FileReader) {
        Object.defineProperty(this, "result", { value: iconData });
        this.onload?.call(
          this,
          new ProgressEvent("load") as ProgressEvent<FileReader>
        );
      }
    );
    fireEvent.change(fileInput, {
      target: { files: [new File(["x"], "small.png", { type: "image/png" })] },
    });
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "common.remove" })
    ).toBeInTheDocument();

    fireEvent.change(
      screen.getByLabelText(
        "settings.sensitive-data.semantic-types.table.title"
      ),
      { target: { value: "With Icon" } }
    );
    fireEvent.click(screen.getByRole("button", { name: "common.create" }));
    expect(
      (onConfirm.mock.calls[0][0] as SemanticTypeSetting_SemanticType).icon
    ).toBe(iconData);
  });

  it("allows submitting with the unchanged icon after an oversized upload is rejected", () => {
    const onConfirm = vi.fn();
    render(
      <SemanticTypeEditSheet
        open
        mode="CREATE"
        item={makeItem({ id: "icon-reject-submit" })}
        submitting={false}
        onConfirm={onConfirm}
        onDismiss={vi.fn()}
        onDirtyChange={vi.fn()}
      />
    );

    fireEvent.change(
      screen.getByLabelText(
        "settings.sensitive-data.semantic-types.table.title"
      ),
      { target: { value: "No Icon Type" } }
    );

    const fileInput = screen.getByLabelText("common.upload") as HTMLInputElement;
    const oversized = new File(["x"], "huge.png", { type: "image/png" });
    Object.defineProperty(oversized, "size", { value: 3 * 1024 * 1024 });
    fireEvent.change(fileInput, { target: { files: [oversized] } });

    expect(screen.getByRole("alert")).toHaveTextContent(
      "settings.sensitive-data.semantic-types.error.icon-too-large"
    );

    const createButton = screen.getByRole("button", { name: "common.create" });
    expect(createButton).not.toBeDisabled();
    fireEvent.click(createButton);

    expect(onConfirm).toHaveBeenCalledTimes(1);
    const saved = onConfirm.mock.calls[0][0] as SemanticTypeSetting_SemanticType;
    expect(saved.title).toBe("No Icon Type");
    expect(saved.icon).toBe("");
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });
});
