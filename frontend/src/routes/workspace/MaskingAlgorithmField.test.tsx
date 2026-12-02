import { create } from "@bufbuild/protobuf";
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
} from "@testing-library/react";
import { useState } from "react";
import { afterEach, describe, expect, test, vi } from "vitest";
import {
  type MaskingAlgorithm,
  MaskingAlgorithm_InnerOuterMask_MaskType,
  MaskingAlgorithmSchema,
} from "@/types/proto-es/v1/org_policy_service_pb";
import {
  describeMaskingAlgorithm,
  MaskingAlgorithmField,
} from "./MaskingAlgorithmField";

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({
    t: (key: string, options?: Record<string, unknown>) =>
      options ? `${key} ${Object.values(options).join(" ")}` : key,
  }),
}));

afterEach(cleanup);

const t = ((key: string) => key) as never;
const prefix = "settings.sensitive-data.algorithms.";

function Harness({
  initial,
  onChange,
}: {
  initial?: MaskingAlgorithm;
  onChange?: (algorithm: MaskingAlgorithm) => void;
}) {
  const [algorithm, setAlgorithm] = useState(initial);
  return (
    <>
      <label htmlFor="algorithm">Masking algorithm</label>
      <MaskingAlgorithmField
        id="algorithm"
        algorithm={algorithm}
        disabled={false}
        showError
        onChange={(next) => {
          setAlgorithm(next);
          onChange?.(next);
        }}
      />
    </>
  );
}

describe("MaskingAlgorithmField", () => {
  test("requires a choice and switches to the chosen kind's defaults", async () => {
    const onChange = vi.fn();
    render(<Harness onChange={onChange} />);

    const kind = screen.getByRole("combobox", { name: "Masking algorithm" });
    expect(kind).toHaveAttribute("aria-invalid", "true");
    expect(screen.getByRole("alert")).toHaveTextContent(
      prefix + "error.algorithm-required"
    );

    fireEvent.click(kind);
    const option = await screen.findByRole("option", {
      name: prefix + "range-mask.self",
    });
    act(() => option.focus());
    fireEvent.keyDown(option, { key: "Enter" });

    expect(onChange.mock.lastCall?.[0].mask).toMatchObject({
      case: "rangeMask",
      value: { slices: [{ start: 0, end: 1, substitution: "*" }] },
    });
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    expect(
      screen.getByRole("textbox", { name: prefix + "range-mask.substitution" })
    ).toHaveValue("*");
  });

  test("adds a range slice after the last one and reports overlaps", () => {
    const onChange = vi.fn();
    render(
      <Harness
        initial={create(MaskingAlgorithmSchema, {
          mask: {
            case: "rangeMask",
            value: { slices: [{ start: 0, end: 2, substitution: "*" }] },
          },
        })}
        onChange={onChange}
      />
    );

    fireEvent.click(screen.getByRole("button", { name: "common.add" }));
    expect(onChange.mock.lastCall?.[0].mask.value.slices).toMatchObject([
      { start: 0, end: 2 },
      { start: 2, end: 3 },
    ]);

    const [, secondSubstitution] = screen.getAllByRole("textbox", {
      name: prefix + "range-mask.substitution",
    });
    fireEvent.change(secondSubstitution, { target: { value: "" } });
    expect(screen.getByRole("alert")).toHaveTextContent(
      prefix + "error.substitution-required"
    );
    expect(secondSubstitution).toHaveAttribute("aria-invalid", "true");
    expect(secondSubstitution).toHaveAccessibleDescription(
      prefix + "error.substitution-required"
    );
    const [firstSubstitution] = screen.getAllByRole("textbox", {
      name: prefix + "range-mask.substitution",
    });
    expect(firstSubstitution).not.toHaveAttribute("aria-invalid");
    expect(firstSubstitution).toHaveAttribute("spellcheck", "false");
    expect(firstSubstitution).toHaveAttribute("autocomplete", "off");

    fireEvent.click(
      screen.getByRole("button", { name: prefix + "range-mask.remove-slice 2" })
    );
    expect(onChange.mock.lastCall?.[0].mask.value.slices).toHaveLength(1);
    expect(
      screen.getByRole("button", { name: prefix + "range-mask.remove-slice 1" })
    ).toBeDisabled();
  });

  test("keeps a cleared slice end empty and invalid instead of 0", () => {
    const onChange = vi.fn();
    render(
      <Harness
        initial={create(MaskingAlgorithmSchema, {
          mask: {
            case: "rangeMask",
            value: { slices: [{ start: 0, end: 2, substitution: "*" }] },
          },
        })}
        onChange={onChange}
      />
    );

    const end = screen.getByLabelText(prefix + "range-mask.slice-end");
    fireEvent.change(end, { target: { value: "" } });
    fireEvent.blur(end);
    expect(onChange.mock.lastCall?.[0].mask.value.slices[0].end).toBeNaN();
    expect(end).toHaveValue("");
    expect(end).toHaveAttribute("aria-invalid", "true");
    expect(screen.getByRole("alert")).toHaveTextContent(
      prefix + "error.slice-invalid-number"
    );
    expect(
      screen.getByLabelText(prefix + "range-mask.slice-start")
    ).not.toHaveAttribute("aria-invalid");
  });

  test("edits the full mask substitution", () => {
    const onChange = vi.fn();
    render(
      <Harness
        initial={create(MaskingAlgorithmSchema, {
          mask: { case: "fullMask", value: { substitution: "" } },
        })}
        onChange={onChange}
      />
    );

    const substitution = screen.getByLabelText(
      prefix + "full-mask.substitution"
    );
    fireEvent.change(substitution, { target: { value: "#" } });
    expect(onChange.mock.lastCall?.[0].mask).toMatchObject({
      case: "fullMask",
      value: { substitution: "#" },
    });
    fireEvent.change(substitution, { target: { value: "#".repeat(17) } });
    expect(substitution).toHaveAttribute("aria-invalid", "true");
    expect(substitution).toHaveAccessibleDescription(
      prefix + "error.substitution-length"
    );
  });

  test("labels the SHA-256 salt and keeps password managers away", () => {
    render(
      <Harness
        initial={create(MaskingAlgorithmSchema, {
          mask: { case: "sha256Mask", value: { salt: "salt" } },
        })}
      />
    );
    const salt = screen.getByLabelText(prefix + "sha256-mask.salt");
    expect(salt).toHaveValue("salt");
    expect(salt).toHaveAttribute("data-1p-ignore");
    expect(salt).toHaveAttribute("autocomplete", "off");
  });

  test("labels the inner/outer mask lengths", () => {
    const onChange = vi.fn();
    render(
      <Harness
        initial={create(MaskingAlgorithmSchema, {
          mask: {
            case: "innerOuterMask",
            value: {
              type: MaskingAlgorithm_InnerOuterMask_MaskType.INNER,
              prefixLen: 1,
              suffixLen: 2,
              substitution: "*",
            },
          },
        })}
        onChange={onChange}
      />
    );

    expect(
      screen.getByLabelText(prefix + "inner-outer-mask.prefix-length")
    ).toHaveValue("1");
    expect(
      screen.getByLabelText(prefix + "inner-outer-mask.suffix-length")
    ).toHaveValue("2");
    expect(
      screen.getByRole("radiogroup", { name: prefix + "inner-outer-mask.type" })
    ).toBeInTheDocument();
  });

  test("describes algorithms without revealing SHA-256 salts", () => {
    expect(describeMaskingAlgorithm(undefined, t)).toBe(
      prefix + "error.algorithm-required"
    );
    expect(
      describeMaskingAlgorithm(
        create(MaskingAlgorithmSchema, {
          mask: { case: "sha256Mask", value: { salt: "secret-salt" } },
        }),
        t
      )
    ).toBe(prefix + "sha256-mask.self");
    expect(
      describeMaskingAlgorithm(
        create(MaskingAlgorithmSchema, {
          mask: {
            case: "innerOuterMask",
            value: {
              type: MaskingAlgorithm_InnerOuterMask_MaskType.OUTER,
              prefixLen: 1,
              suffixLen: 2,
              substitution: "*",
            },
          },
        }),
        t
      )
    ).toBe(
      `${prefix}inner-outer-mask.self: ${prefix}inner-outer-mask.outer-mask, 1 / 2, "*"`
    );
  });
});
