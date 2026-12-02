import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { useSemanticTypes } from "./useSemanticTypes";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT =
  true;

vi.mock("./useCatalogTags", () => ({
  useCatalogTags: () => ({
    semanticTypes: [
      { id: "bb.email", title: "Email" },
      { id: "employee_id", title: "Employee ID" },
    ],
  }),
}));

function SemanticTypeList() {
  const { configuredSemanticTypes, semanticTypes } = useSemanticTypes();
  return (
    <div
      data-configured={configuredSemanticTypes.map(({ id }) => id).join(",")}
      data-all={semanticTypes.map(({ id }) => id).join(",")}
    />
  );
}

let container: HTMLDivElement;
let root: ReturnType<typeof createRoot>;

beforeEach(() => {
  container = document.createElement("div");
  root = createRoot(container);
});

afterEach(() => {
  act(() => root.unmount());
});

describe("useSemanticTypes", () => {
  test("separates custom types from the full list", () => {
    act(() => root.render(<SemanticTypeList />));

    const result = container.firstElementChild;
    expect(result?.getAttribute("data-configured")).toBe("employee_id");
    expect(result?.getAttribute("data-all")).toBe("bb.email,employee_id");
  });
});
