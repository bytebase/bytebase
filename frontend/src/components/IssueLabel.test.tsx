import { create } from "@bufbuild/protobuf";
import { render, screen } from "@testing-library/react";
import { describe, expect, test } from "vitest";
import { LabelSchema } from "@/types/proto-es/v1/project_service_pb";
import { hexToColor } from "@/utils";
import { IssueLabel } from "./IssueLabel";

describe("IssueLabel", () => {
  test("renders a round tinted pill with darkened text for bright label colors", () => {
    const label = create(LabelSchema, {
      value: "release-4.2",
      color: hexToColor("#facc15"),
    });

    render(<IssueLabel label={label} />);

    const pill = screen.getByText("release-4.2");
    expect(pill).toHaveAttribute("data-slot", "issue-label");
    expect(pill).toHaveClass("rounded-full");
    expect(pill.style.backgroundColor).toBeTruthy();
    expect(pill.style.color).toBeTruthy();
    expect(pill.style.color).not.toBe("rgb(250, 204, 21)");
  });

  test("falls back to neutral tokens when the label has no color", () => {
    const label = create(LabelSchema, {
      value: "cleanup",
    });

    render(<IssueLabel label={label} />);

    const pill = screen.getByText("cleanup");
    expect(pill).toHaveClass("rounded-full", "bg-control-bg-hover", "text-control");
    expect(pill.style.backgroundColor).toBe("");
  });
});
