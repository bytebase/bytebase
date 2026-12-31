import { expect, test } from "vitest";
import { cn } from "./utils";

test("keeps compact type independent of control text color", () => {
  expect(cn("text-compact", "text-control")).toBe("text-compact text-control");
  expect(cn("text-control", "text-compact")).toBe("text-control text-compact");
  expect(cn("text-sm text-control", "text-compact text-error")).toBe(
    "text-compact text-error"
  );
  expect(cn("text-compact text-control", "text-sm")).toBe(
    "text-control text-sm"
  );
});
