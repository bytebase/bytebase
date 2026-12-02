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
  useTranslation: () => ({ t: (key: string) => key }),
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
    <MaskingAlgorithmField
      algorithm={algorithm}
      disabled={false}
      showError
      onChange={(next) => {
        setAlgorithm(next);
        onChange?.(next);
      }}
    />
  );
}

describe("MaskingAlgorithmField", () => {
  test("requires a choice and switches to the chosen kind's defaults", async () => {
    const onChange = vi.fn();
    render(<Harness onChange={onChange} />);

    const kind = screen.getByRole("combobox", {
      name: prefix + "table.masking-type",
    });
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
  });

  test("edits the full mask substitution and the SHA-256 salt", () => {
    const onChange = vi.fn();
    render(
      <Harness
        initial={create(MaskingAlgorithmSchema, {
          mask: { case: "fullMask", value: { substitution: "" } },
        })}
        onChange={onChange}
      />
    );

    fireEvent.change(
      screen.getByRole("textbox", { name: prefix + "full-mask.substitution" }),
      { target: { value: "#" } }
    );
    expect(onChange.mock.lastCall?.[0].mask).toMatchObject({
      case: "fullMask",
      value: { substitution: "#" },
    });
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
