// @vitest-environment node
import { describe, expect, it } from "vitest";
import { excludeUntaggedLevels } from "./levelCondition";

const level = "resource.tags.bb.level";
const condition = (operator: string, value: number) => ({
  type: "Condition",
  operator,
  args: [level, value],
});

describe("excludeUntaggedLevels", () => {
  it.each(["_<_", "_<=_"])(
    "bounds an upper %s level comparison below by level > 0",
    (operator) => {
      expect(
        excludeUntaggedLevels({
          type: "ConditionGroup",
          operator: "_&&_",
          args: [condition(operator, 2)],
        } as never)
      ).toEqual({
        type: "ConditionGroup",
        operator: "_&&_",
        args: [
          {
            type: "ConditionGroup",
            operator: "_&&_",
            args: [condition("_>_", 0), condition(operator, 2)],
          },
        ],
      });
    }
  );

  it.each([
    ["_>_", 0],
    ["_>=_", 1],
  ])(
    "does not duplicate an enclosing conjunction's %s %i floor, even inside OR",
    (operator, value) => {
      const guarded = {
        type: "ConditionGroup",
        operator: "_&&_",
        args: [
          condition(operator, value),
          {
            type: "ConditionGroup",
            operator: "_||_",
            args: [
              condition("_<=_", 2),
              {
                type: "Condition",
                operator: "_==_",
                args: ["resource.column_name", "email"],
              },
            ],
          },
        ],
      };
      expect(excludeUntaggedLevels(guarded as never)).toEqual(guarded);
    }
  );

  it("leaves lower bounds, equality, and other factors unchanged", () => {
    const expr = {
      type: "ConditionGroup",
      operator: "_||_",
      args: [
        condition("_>=_", 3),
        condition("_==_", 0),
        {
          type: "Condition",
          operator: "_<_",
          args: ["statement.affected_rows", 10],
        },
      ],
    };
    expect(excludeUntaggedLevels(expr as never)).toEqual(expr);
  });
});
