import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, test, vi } from "vitest";
import { CustomTagSheet } from "./CustomTagSheet";

vi.mock("react-i18next", () => ({
  useTranslation: () => ({
    t: (key: string, options?: Record<string, unknown>) =>
      options ? `${key} ${Object.values(options).join(" ")}` : key,
  }),
}));

afterEach(cleanup);

const renderSheet = (onSave = vi.fn(async () => {}), onClose = vi.fn()) => {
  render(
    <CustomTagSheet
      open
      customTag={undefined}
      otherKeys={[]}
      onClose={onClose}
      onSave={onSave}
    />
  );
  return { onSave, onClose };
};

describe("CustomTagSheet", () => {
  test("treats the key as an identifier", () => {
    renderSheet();
    const key = screen.getByLabelText("common.key");
    expect(key).toHaveAttribute("spellcheck", "false");
    expect(key).toHaveAttribute("autocomplete", "off");
    expect(key).toHaveAttribute(
      "placeholder",
      "settings.catalog-tags.custom-tags.key-placeholder"
    );
  });

  test("submits on Enter with a value typed but not yet added", async () => {
    const { onSave, onClose } = renderSheet();
    fireEvent.change(screen.getByLabelText("common.key"), {
      target: { value: "domain" },
    });
    fireEvent.change(
      screen.getByLabelText("settings.catalog-tags.custom-tags.allowed-values"),
      { target: { value: " HR " } }
    );
    const create = screen.getByRole("button", { name: "common.create" });
    expect(create).toHaveAttribute("type", "submit");
    expect(create).toBeEnabled();

    fireEvent.submit(create.closest("form")!);
    await vi.waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(onSave).toHaveBeenCalledWith({
      key: "domain",
      title: "",
      allowedValues: ["HR"],
    });
  });

  test("stays open and shows progress while saving", async () => {
    let finish = () => {};
    const onSave = vi.fn(
      () =>
        new Promise<void>((resolve) => {
          finish = resolve;
        })
    );
    const { onClose } = renderSheet(onSave);
    fireEvent.change(screen.getByLabelText("common.key"), {
      target: { value: "domain" },
    });
    const values = screen.getByLabelText(
      "settings.catalog-tags.custom-tags.allowed-values"
    );
    fireEvent.change(values, { target: { value: "HR" } });
    fireEvent.keyDown(values, { key: "Enter" });
    fireEvent.click(screen.getByRole("button", { name: "common.create" }));

    const pending = await screen.findByRole("button", {
      name: "common.creating",
    });
    expect(pending).toBeDisabled();
    expect(pending).toHaveAttribute("aria-busy", "true");
    fireEvent.click(screen.getByRole("button", { name: "common.close" }));
    expect(onClose).not.toHaveBeenCalled();

    finish();
    await vi.waitFor(() => expect(onClose).toHaveBeenCalledOnce());
  });
});
