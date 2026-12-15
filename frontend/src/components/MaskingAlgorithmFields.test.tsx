import { create } from "@bufbuild/protobuf";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { isEqual } from "lodash-es";
import { afterEach, describe, expect, it, vi } from "vitest";
import {
  type Algorithm,
  Algorithm_FullMaskSchema,
  Algorithm_RangeMask_SliceSchema,
  Algorithm_RangeMaskSchema,
  AlgorithmSchema,
} from "@/types/proto-es/v1/setting_service_pb";
import {
  isValidRangeSliceBounds,
  type MaskingAlgorithmChange,
  MaskingAlgorithmFields,
  nextRangeMaskSlice,
  validateRangeMaskSlices,
} from "./MaskingAlgorithmFields";

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({ t: (key: string) => key }),
}));

afterEach(cleanup);

const slice = (start: number, end: number, substitution = "*") => ({
  start,
  end,
  substitution,
});

const rangeMask = (...slices: ReturnType<typeof slice>[]): Algorithm =>
  create(AlgorithmSchema, {
    mask: {
      case: "rangeMask",
      value: create(Algorithm_RangeMaskSchema, {
        slices: slices.map((s) => create(Algorithm_RangeMask_SliceSchema, s)),
      }),
    },
  });

const fullMask = (substitution: string): Algorithm =>
  create(AlgorithmSchema, {
    mask: {
      case: "fullMask",
      value: create(Algorithm_FullMaskSchema, { substitution }),
    },
  });

const renderFields = (initialAlgorithm?: Algorithm) => {
  const onChange = vi.fn<(next: MaskingAlgorithmChange) => void>();
  render(
    <MaskingAlgorithmFields
      initialAlgorithm={initialAlgorithm}
      submitted
      onChange={onChange}
    />
  );
  const last = () => onChange.mock.calls[onChange.mock.calls.length - 1][0];
  return { onChange, last };
};

const sliceInputs = (label: "slice-start" | "slice-end") =>
  screen.getAllByLabelText(
    new RegExp(`settings\\.sensitive-data\\.algorithms\\.range-mask\\.${label}`)
  );

describe("isValidRangeSliceBounds", () => {
  it.each([
    [0, 1],
    [2, 5],
    [2, -1],
    [0, -3],
    [-4, -1],
  ])("accepts start=%d end=%d", (start, end) => {
    expect(isValidRangeSliceBounds(start, end)).toBe(true);
  });

  it.each([
    [1, 1],
    [3, 1],
    [-1, -1],
    [-1, -3],
    [-2, 0],
    [-2, 3],
    [1.5, 3],
    [0, 2.5],
    [Number.NaN, 1],
    [0, 2 ** 31],
  ])("rejects start=%d end=%d", (start, end) => {
    expect(isValidRangeSliceBounds(start, end)).toBe(false);
  });
});

describe("validateRangeMaskSlices", () => {
  it("reports overlap only between slices anchored to the same end", () => {
    expect(validateRangeMaskSlices([slice(0, 3), slice(2, 4)])).toBe(
      "slice-overlap"
    );
    expect(validateRangeMaskSlices([slice(-4, -2), slice(-3, -1)])).toBe(
      "slice-overlap"
    );
    expect(validateRangeMaskSlices([slice(0, 3), slice(3, 4)])).toBe("");
    expect(validateRangeMaskSlices([slice(0, 3), slice(-2, -1)])).toBe("");
    expect(validateRangeMaskSlices([slice(1, -1), slice(0, 2)])).toBe("");
  });

  it("rejects fractional bounds", () => {
    expect(validateRangeMaskSlices([slice(0, 1.5)])).toBe(
      "slice-invalid-number"
    );
  });
});

describe("nextRangeMaskSlice", () => {
  it("starts after the furthest head-anchored end", () => {
    expect(nextRangeMaskSlice([])).toEqual(slice(0, 1));
    expect(nextRangeMaskSlice([slice(0, 4)])).toEqual(slice(4, 5));
    expect(nextRangeMaskSlice([slice(5, 8), slice(0, 2)])).toEqual(
      slice(8, 9)
    );
    expect(nextRangeMaskSlice([slice(-3, -1)])).toEqual(slice(0, 1));
  });
});

describe("MaskingAlgorithmFields", () => {
  it("adds a non-overlapping slice after a wide slice", () => {
    const { last } = renderFields(rangeMask(slice(0, 4)));

    fireEvent.click(screen.getByRole("button", { name: "common.add" }));

    expect(last().errorMessage).toBe("");
    const value = last().algorithm.mask;
    expect(value.case).toBe("rangeMask");
    expect(
      value.case === "rangeMask" &&
        value.value.slices.map(({ start, end }) => [start, end])
    ).toEqual([
      [0, 4],
      [4, 5],
    ]);
  });

  it("accepts stored negative-bound slices without errors", () => {
    const initial = rangeMask(slice(2, -1), slice(-4, -2));
    const { last } = renderFields(initial);

    expect(last().errorMessage).toBe("");
    expect(isEqual(last().algorithm, initial)).toBe(true);
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("keeps a negative end when the start of a slice is edited", () => {
    const { last } = renderFields(rangeMask(slice(2, -1)));

    fireEvent.change(sliceInputs("slice-start")[0], {
      target: { value: "3" },
    });

    const value = last().algorithm.mask;
    expect(
      value.case === "rangeMask" &&
        value.value.slices.map(({ start, end }) => [start, end])
    ).toEqual([[3, -1]]);
    expect(last().errorMessage).toBe("");
  });

  it("rejects fractional slice bounds", () => {
    const { last } = renderFields(rangeMask(slice(0, 2)));

    fireEvent.change(sliceInputs("slice-end")[0], {
      target: { value: "1.5" },
    });

    expect(last().errorMessage).toBe(
      "settings.sensitive-data.algorithms.error.slice-invalid-number"
    );
    expect(screen.getByRole("alert")).toHaveTextContent(
      "settings.sensitive-data.algorithms.error.slice-invalid-number"
    );
  });

  it("shows the default for an empty stored full-mask substitution without changing it", () => {
    const initial = fullMask("");
    const { last } = renderFields(initial);

    const input = screen.getByLabelText(
      /settings\.sensitive-data\.algorithms\.full-mask\.substitution/
    );
    expect(input).toHaveValue("******");
    expect(isEqual(last().algorithm, initial)).toBe(true);
    expect(last().errorMessage).toBe("");

    fireEvent.change(input, { target: { value: "#" } });
    expect(isEqual(last().algorithm, fullMask("#"))).toBe(true);
  });

  it("defaults new full-mask algorithms to ******", () => {
    const { last } = renderFields();

    expect(isEqual(last().algorithm, fullMask("******"))).toBe(true);
  });

  it("flags hasUnserializedDraft when clearing an empty stored full-mask substitution", () => {
    const initial = fullMask("");
    const { last } = renderFields(initial);

    const input = screen.getByLabelText(
      /settings\.sensitive-data\.algorithms\.full-mask\.substitution/
    );
    expect(last().hasUnserializedDraft).toBe(false);

    fireEvent.change(input, { target: { value: "" } });
    expect(last().hasUnserializedDraft).toBe(true);
    expect(last().errorMessage).toBe(
      "settings.sensitive-data.algorithms.error.substitution-required"
    );
  });

  it("allows clearing and typing negative bounds in range-mask inputs without snapping to 0", () => {
    const { last } = renderFields(rangeMask(slice(0, 2)));
    const startInput = sliceInputs("slice-start")[0];
    const endInput = sliceInputs("slice-end")[0];

    expect(last().hasUnserializedDraft).toBe(false);

    fireEvent.change(startInput, { target: { value: "0.5" } });
    expect(last().hasUnserializedDraft).toBe(true);
    expect(last().errorMessage).toBe(
      "settings.sensitive-data.algorithms.error.slice-invalid-number"
    );

    fireEvent.change(startInput, { target: { value: "0" } });
    expect(last().hasUnserializedDraft).toBe(false);

    fireEvent.change(endInput, { target: { value: "" } });
    expect(endInput).toHaveValue("");
    expect(last().hasUnserializedDraft).toBe(true);
    expect(last().errorMessage).toBe(
      "settings.sensitive-data.algorithms.error.slice-invalid-number"
    );

    fireEvent.change(endInput, { target: { value: "-" } });
    expect(endInput).toHaveValue("-");
    expect(last().hasUnserializedDraft).toBe(true);
    expect(last().errorMessage).toBe(
      "settings.sensitive-data.algorithms.error.slice-invalid-number"
    );

    fireEvent.change(endInput, { target: { value: "-4" } });
    expect(endInput).toHaveValue("-4");
    expect(last().hasUnserializedDraft).toBe(false);
    expect(last().errorMessage).toBe("");
    const value = last().algorithm.mask;
    expect(
      value.case === "rangeMask" &&
        value.value.slices.map(({ start, end }) => [start, end])
    ).toEqual([[0, -4]]);
  });
});
