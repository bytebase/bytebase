import { cleanup, render } from "@testing-library/react";
import { afterEach, describe, expect, test } from "vitest";
import { SemanticTypeIcon } from "./SemanticTypeIcon";

afterEach(cleanup);

describe("SemanticTypeIcon", () => {
  test.each([
    ["", "-"],
    ["📧", "📧"],
    ["data:image/png;base64,AAAA", ""],
  ])("renders %j in the same fixed-size box", (icon, text) => {
    const { container } = render(<SemanticTypeIcon icon={icon} />);
    const box = container.firstElementChild;
    expect(box).toHaveClass("size-6", "shrink-0");
    expect(box).toHaveTextContent(text);
  });
});
