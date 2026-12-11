import { create } from "@bufbuild/protobuf";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import {
  Algorithm_FullMaskSchema,
  Algorithm_InnerOuterMask_MaskType,
  Algorithm_InnerOuterMaskSchema,
  Algorithm_MD5MaskSchema,
  AlgorithmSchema,
} from "@/types/proto-es/v1/setting_service_pb";
import { MaskingAlgorithmDrawer } from "./MaskingAlgorithmDrawer";

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({ t: (key: string) => key }),
}));

afterEach(cleanup);

describe("MaskingAlgorithmDrawer", () => {
  it("hides MD5 for new algorithms, uses RadioGroup, supports SHA-256, and wires FormError aria-describedby", () => {
    const onApply = vi.fn();
    const onDismiss = vi.fn();

    render(
      <MaskingAlgorithmDrawer open onApply={onApply} onDismiss={onDismiss} />
    );

    // Masking type uses a RadioGroup and omits MD5 for new algorithms.
    expect(
      screen.getByRole("radiogroup", {
        name: "settings.sensitive-data.algorithms.table.masking-type",
      })
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("radio", {
        name: /settings\.sensitive-data\.algorithms\.md5-mask\.self/,
      })
    ).not.toBeInTheDocument();

    // Fresh full-mask defaults to ****** with no premature validation error.
    const subInput = screen.getByLabelText(
      /settings\.sensitive-data\.algorithms\.full-mask\.substitution/
    );
    expect(subInput).toHaveValue("******");
    expect(
      screen.queryByText(
        "settings.sensitive-data.algorithms.error.substitution-required"
      )
    ).not.toBeInTheDocument();

    // Clearing substitution and blurring shows FormError wired via aria-describedby.
    fireEvent.change(subInput, { target: { value: "" } });
    fireEvent.blur(subInput);
    const err = screen.getByRole("alert");
    expect(err).toHaveTextContent(
      "settings.sensitive-data.algorithms.error.substitution-required"
    );
    expect(err.id).toBeTruthy();
    expect(subInput).toHaveAttribute("aria-invalid", "true");
    expect(subInput).toHaveAttribute("aria-describedby", err.id);

    // Switching to SHA-256 and submitting applies sha256Mask cleanly.
    fireEvent.click(
      screen.getByRole("radio", {
        name: "settings.sensitive-data.algorithms.sha256-mask.self",
      })
    );
    fireEvent.click(screen.getByRole("button", { name: "common.create" }));

    expect(onApply).toHaveBeenCalledTimes(1);
    expect(onApply.mock.calls[0][0].mask.case).toBe("sha256Mask");
  });

  it("shows ****** for an API-created empty FullMask substitution without marking it dirty", () => {
    const onApply = vi.fn();
    const onDismiss = vi.fn();
    const emptyFullMask = create(AlgorithmSchema, {
      mask: {
        case: "fullMask",
        value: create(Algorithm_FullMaskSchema, { substitution: "" }),
      },
    });

    render(
      <MaskingAlgorithmDrawer
        open
        algorithm={emptyFullMask}
        onApply={onApply}
        onDismiss={onDismiss}
      />
    );

    const subInput = screen.getByLabelText(
      /settings\.sensitive-data\.algorithms\.full-mask\.substitution/
    );
    expect(subInput).toHaveValue("******");
    expect(screen.getByRole("button", { name: "common.update" })).toBeDisabled();

    fireEvent.change(subInput, { target: { value: "#" } });
    fireEvent.submit(subInput.closest("form")!);
    expect(onApply).toHaveBeenCalledTimes(1);
    expect(onApply.mock.calls[0][0].mask).toEqual(
      expect.objectContaining({
        case: "fullMask",
        value: expect.objectContaining({ substitution: "#" }),
      })
    );
  });

  it("validates substitution limits by UTF-8 byte length across FullMask, InnerOuterMask, and RangeMask", () => {
    const onApply = vi.fn();
    render(<MaskingAlgorithmDrawer open onApply={onApply} onDismiss={vi.fn()} />);

    // FullMask: 4 emojis = 16 UTF-8 bytes (allowed), 6 CJK chars = 18 UTF-8 bytes (rejected).
    const fullSub = screen.getByLabelText(
      /settings\.sensitive-data\.algorithms\.full-mask\.substitution/
    );
    fireEvent.change(fullSub, { target: { value: "🙂".repeat(4) } });
    fireEvent.blur(fullSub);
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();

    fireEvent.change(fullSub, { target: { value: "中".repeat(6) } });
    fireEvent.blur(fullSub);
    expect(screen.getByRole("alert")).toHaveTextContent(
      "settings.sensitive-data.algorithms.error.substitution-length"
    );

    // InnerOuterMask: 6 CJK chars = 18 UTF-8 bytes (rejected).
    fireEvent.click(
      screen.getByRole("radio", {
        name: "settings.sensitive-data.algorithms.inner-outer-mask.self",
      })
    );
    const ioSub = screen.getByLabelText(
      /settings\.sensitive-data\.algorithms\.range-mask\.substitution/
    );
    fireEvent.change(ioSub, { target: { value: "中".repeat(6) } });
    fireEvent.blur(ioSub);
    const ioErr = screen.getByRole("alert");
    expect(ioErr).toHaveTextContent(
      "settings.sensitive-data.algorithms.error.substitution-length"
    );
    expect(ioSub).toHaveAttribute("aria-describedby", ioErr.id);

    // RangeMask: 5 emojis = 20 UTF-8 bytes (rejected).
    fireEvent.click(
      screen.getByRole("radio", {
        name: "settings.sensitive-data.algorithms.range-mask.self",
      })
    );
    const rangeSub = screen.getByLabelText(
      /settings\.sensitive-data\.algorithms\.range-mask\.substitution/
    );
    fireEvent.change(rangeSub, { target: { value: "🙂".repeat(5) } });
    fireEvent.blur(rangeSub);
    const rangeErr = screen.getByRole("alert");
    expect(rangeErr).toHaveTextContent(
      "settings.sensitive-data.algorithms.error.substitution-length"
    );
    expect(rangeSub).toHaveAttribute("aria-describedby", rangeErr.id);
    expect(onApply).not.toHaveBeenCalled();
  });

  it("preserves separate drafts when switching algorithm tabs and resets on reopen", () => {
    const onApply = vi.fn();
    const { rerender } = render(
      <MaskingAlgorithmDrawer open onApply={onApply} onDismiss={vi.fn()} />
    );

    const fullSub = screen.getByLabelText(
      /settings\.sensitive-data\.algorithms\.full-mask\.substitution/
    );
    fireEvent.change(fullSub, { target: { value: "REDACTED" } });

    fireEvent.click(
      screen.getByRole("radio", {
        name: "settings.sensitive-data.algorithms.inner-outer-mask.self",
      })
    );
    const ioSub = screen.getByLabelText(
      /settings\.sensitive-data\.algorithms\.range-mask\.substitution/
    );
    fireEvent.change(ioSub, { target: { value: "##" } });

    // Switching back to full-mask preserves REDACTED.
    fireEvent.click(
      screen.getByRole("radio", {
        name: "settings.sensitive-data.algorithms.full-mask.self",
      })
    );
    expect(
      screen.getByLabelText(
        /settings\.sensitive-data\.algorithms\.full-mask\.substitution/
      )
    ).toHaveValue("REDACTED");

    // Closing and reopening with a different algorithm resets state to the new prop.
    const nextAlgo = create(AlgorithmSchema, {
      mask: {
        case: "innerOuterMask",
        value: create(Algorithm_InnerOuterMaskSchema, {
          type: Algorithm_InnerOuterMask_MaskType.OUTER,
          prefixLen: 2,
          suffixLen: 3,
          substitution: "X",
        }),
      },
    });
    rerender(
      <MaskingAlgorithmDrawer
        open={false}
        algorithm={nextAlgo}
        onApply={onApply}
        onDismiss={vi.fn()}
      />
    );
    rerender(
      <MaskingAlgorithmDrawer
        open
        algorithm={nextAlgo}
        onApply={onApply}
        onDismiss={vi.fn()}
      />
    );

    expect(
      screen.getByLabelText(
        /settings\.sensitive-data\.algorithms\.range-mask\.substitution/
      )
    ).toHaveValue("X");
  });

  it("shows MD5 with a legacy badge only when editing an existing MD5 algorithm", () => {
    const onApply = vi.fn();
    const onDismiss = vi.fn();
    const md5Algorithm = create(AlgorithmSchema, {
      mask: {
        case: "md5Mask",
        value: create(Algorithm_MD5MaskSchema, { salt: "existing-salt" }),
      },
    });

    render(
      <MaskingAlgorithmDrawer
        open
        algorithm={md5Algorithm}
        onApply={onApply}
        onDismiss={onDismiss}
      />
    );

    expect(
      screen.getByRole("radio", {
        name: /settings\.sensitive-data\.algorithms\.md5-mask\.self/,
      })
    ).toBeInTheDocument();
    expect(
      screen.getByText("settings.sensitive-data.algorithms.legacy")
    ).toBeInTheDocument();
    expect(
      screen.getByLabelText(
        /settings\.sensitive-data\.algorithms\.md5-mask\.salt/
      )
    ).toHaveValue("existing-salt");
  });

  it("rejects outer InnerOuterMask when both prefix and suffix are 0 and allows submit once a margin is set", () => {
    const onApply = vi.fn();
    render(<MaskingAlgorithmDrawer open onApply={onApply} onDismiss={vi.fn()} />);

    fireEvent.click(
      screen.getByRole("radio", {
        name: "settings.sensitive-data.algorithms.inner-outer-mask.self",
      })
    );
    fireEvent.click(
      screen.getByRole("radio", {
        name: "settings.sensitive-data.algorithms.inner-outer-mask.outer-mask",
      })
    );
    fireEvent.click(screen.getByRole("button", { name: "common.create" }));

    expect(onApply).not.toHaveBeenCalled();
    expect(screen.getByRole("alert")).toHaveTextContent(
      "settings.sensitive-data.algorithms.error.outer-margin-required"
    );

    const prefixInput = screen.getByLabelText(
      /settings\.sensitive-data\.algorithms\.inner-outer-mask\.prefix-length/
    );
    fireEvent.change(prefixInput, { target: { value: "2" } });
    fireEvent.blur(prefixInput);
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "common.create" }));
    expect(onApply).toHaveBeenCalledTimes(1);
    expect(onApply.mock.calls[0][0].mask).toEqual(
      expect.objectContaining({
        case: "innerOuterMask",
        value: expect.objectContaining({
          type: Algorithm_InnerOuterMask_MaskType.OUTER,
          prefixLen: 2,
          suffixLen: 0,
          substitution: "*",
        }),
      })
    );
  });

  it("disables Update until dirty when editing a persisted algorithm unless allowUnchangedSubmit is set", () => {
    const onApply = vi.fn();
    const existing = create(AlgorithmSchema, {
      mask: {
        case: "fullMask",
        value: create(Algorithm_FullMaskSchema, { substitution: "******" }),
      },
    });

    const { rerender } = render(
      <MaskingAlgorithmDrawer
        open
        algorithm={existing}
        onApply={onApply}
        onDismiss={vi.fn()}
      />
    );

    const cancelBtn = screen.getByRole("button", { name: "common.cancel" });
    expect(cancelBtn).toBeInTheDocument();
    const updateBtn = screen.getByRole("button", { name: "common.update" });
    expect(updateBtn).toBeDisabled();

    // Modifying substitution enables Update and submits.
    const subInput = screen.getByLabelText(
      /settings\.sensitive-data\.algorithms\.full-mask\.substitution/
    );
    fireEvent.change(subInput, { target: { value: "MASKED" } });
    expect(updateBtn).not.toBeDisabled();
    fireEvent.click(updateBtn);
    expect(onApply).toHaveBeenCalledTimes(1);

    // With allowUnchangedSubmit, Update is enabled immediately on reopen.
    onApply.mockClear();
    rerender(
      <MaskingAlgorithmDrawer
        open={false}
        algorithm={existing}
        allowUnchangedSubmit
        onApply={onApply}
        onDismiss={vi.fn()}
      />
    );
    rerender(
      <MaskingAlgorithmDrawer
        open
        algorithm={existing}
        allowUnchangedSubmit
        onApply={onApply}
        onDismiss={vi.fn()}
      />
    );
    const updateAllowed = screen.getByRole("button", { name: "common.update" });
    expect(updateAllowed).not.toBeDisabled();
    fireEvent.click(updateAllowed);
    expect(onApply).toHaveBeenCalledTimes(1);
  });
});
