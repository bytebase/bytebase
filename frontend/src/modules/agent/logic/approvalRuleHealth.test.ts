// @vitest-environment node
import { create } from "@bufbuild/protobuf";
import { describe, expect, test } from "vitest";
import {
  WorkspaceApprovalSetting_Rule_Source as Source,
  WorkspaceApprovalSetting_RuleSchema,
} from "@/types/proto-es/v1/setting_service_pb";
import {
  checkApprovalConfigurationHealth,
  getApprovalRuleDraftHealthCheck,
} from "./approvalRuleHealth";

const rule = (
  expression: string,
  title = "Approval",
  source = Source.CHANGE_DATABASE
) =>
  create(WorkspaceApprovalSetting_RuleSchema, {
    source,
    condition: { expression },
    template: { title, flow: { roles: ["roles/projectOwner"] } },
  });

describe("checkApprovalConfigurationHealth", () => {
  test("preserves the saved-check shape and exact literal condition semantics", () => {
    const absent = rule("");
    absent.condition = undefined;
    const rules = [
      absent,
      rule(""),
      rule(" "),
      rule(" true "),
      rule("true"),
      rule("other"),
    ];

    expect(checkApprovalConfigurationHealth(rules)).toEqual({
      checks: [
        "empty_condition",
        "shadowed_by_catch_all",
        "duplicate_condition",
      ],
      checkedRules: 6,
      partial: false,
      findings: [
        { kind: "empty_condition", rulePosition: 1 },
        { kind: "empty_condition", rulePosition: 2 },
        {
          kind: "shadowed_by_catch_all",
          rulePosition: 6,
          earlierRulePosition: 5,
        },
      ],
    });
  });

  test("retains original positions when unknown sources are omitted", () => {
    expect(
      checkApprovalConfigurationHealth([
        rule("true", "Unknown", 999 as Source),
        rule("same"),
        rule("same"),
      ])
    ).toMatchObject({
      checkedRules: 2,
      partial: true,
      findings: [
        {
          kind: "duplicate_condition",
          rulePosition: 3,
          earlierRulePosition: 2,
        },
      ],
    });
  });
});

describe("getApprovalRuleDraftHealthCheck", () => {
  test("reports an appended candidate blocked by an earlier exact condition", () => {
    const before = [rule("same", "Existing")];

    expect(
      getApprovalRuleDraftHealthCheck(
        before,
        [...before, rule("same", "Candidate")],
        1
      )
    ).toEqual({
      warnings: [
        {
          kind: "duplicate_condition",
          rulePosition: 2,
          earlierRulePosition: 1,
          ruleTitle: "Candidate",
          earlierRuleTitle: "Existing",
        },
      ],
      checkedRules: 2,
      partial: false,
      candidateChecked: true,
    });
  });

  test("reports an appended candidate blocked by a same-source catch-all", () => {
    const before = [rule("true", "All database changes")];

    expect(
      getApprovalRuleDraftHealthCheck(
        before,
        [...before, rule("candidate", "Candidate")],
        1
      ).warnings
    ).toEqual([
      {
        kind: "shadowed_by_catch_all",
        rulePosition: 2,
        earlierRulePosition: 1,
        ruleTitle: "Candidate",
        earlierRuleTitle: "All database changes",
      },
    ]);
  });

  test("reports downstream rules newly blocked by an edited catch-all", () => {
    const before = [
      rule("first", "First"),
      rule("second", "Second"),
      rule("access", "Access", Source.REQUEST_ACCESS),
      rule("last", "Last"),
    ];
    const proposed = [rule("true", "Edited"), ...before.slice(1)];

    expect(
      getApprovalRuleDraftHealthCheck(before, proposed, 0).warnings
    ).toEqual([
      {
        kind: "shadowed_by_catch_all",
        rulePosition: 2,
        earlierRulePosition: 1,
        ruleTitle: "Second",
        earlierRuleTitle: "Edited",
      },
      {
        kind: "shadowed_by_catch_all",
        rulePosition: 4,
        earlierRulePosition: 1,
        ruleTitle: "Last",
        earlierRuleTitle: "Edited",
      },
    ]);
  });

  test("reports downstream rules newly duplicated by an edited condition", () => {
    const before = [rule("first", "First"), rule("second", "Second")];

    expect(
      getApprovalRuleDraftHealthCheck(
        before,
        [rule("second", "Edited"), before[1]],
        0
      ).warnings
    ).toEqual([
      {
        kind: "duplicate_condition",
        rulePosition: 2,
        earlierRulePosition: 1,
        ruleTitle: "Second",
        earlierRuleTitle: "Edited",
      },
    ]);
  });

  test("suppresses unrelated saved warnings while retaining a new candidate warning", () => {
    const before = [rule(""), rule("same", "Original"), rule("same")];

    expect(
      getApprovalRuleDraftHealthCheck(
        before,
        [...before, rule("same", "Candidate")],
        3
      ).warnings
    ).toEqual([
      {
        kind: "duplicate_condition",
        rulePosition: 4,
        earlierRulePosition: 2,
        ruleTitle: "Candidate",
        earlierRuleTitle: "Original",
      },
    ]);
  });

  test.each([
    ["duplicate", ["first", "same", "same"], ["true", "same", "same"]],
    ["catch-all", ["first", "true", "same"], ["true", "true", "same"]],
  ])(
    "does not resurface a previously blocked rule when its %s blocker changes",
    (_label, beforeConditions, proposedConditions) => {
      const before = beforeConditions.map((condition) => rule(condition));
      const proposed = proposedConditions.map((condition) => rule(condition));

      expect(
        getApprovalRuleDraftHealthCheck(before, proposed, 0).warnings
      ).toEqual([
        {
          kind: "shadowed_by_catch_all",
          rulePosition: 2,
          earlierRulePosition: 1,
          ruleTitle: "Approval",
          earlierRuleTitle: "Approval",
        },
      ]);
    }
  );

  test("does not resurface an edited blocked rule when its condition changes", () => {
    const before = [rule("same"), rule("true"), rule("same", "Candidate")];
    const proposed = [...before.slice(0, 2), rule("other", "Edited")];

    expect(
      getApprovalRuleDraftHealthCheck(before, proposed, 2).warnings
    ).toEqual([]);
  });

  test("does not resurface a catch-all-blocked rule that becomes a duplicate", () => {
    const before = [rule("true"), rule("same", "Later")];
    const proposed = [rule("same", "Edited"), before[1]];

    expect(
      getApprovalRuleDraftHealthCheck(before, proposed, 0).warnings
    ).toEqual([]);
  });

  test("suppresses unchanged empty warnings even when the title changes", () => {
    const before = [rule("", "Original"), rule("other")];
    const proposed = [rule("", "Edited"), before[1]];

    expect(
      getApprovalRuleDraftHealthCheck(before, proposed, 0).warnings
    ).toEqual([]);
  });

  test("reports a newly empty condition without exposing its previous condition", () => {
    const before = [rule("private_condition", "Original")];

    expect(
      getApprovalRuleDraftHealthCheck(before, [rule("", "Edited")], 0).warnings
    ).toEqual([
      { kind: "empty_condition", rulePosition: 1, ruleTitle: "Edited" },
    ]);
  });

  test("keeps fallback and every source independent", () => {
    const before = [
      rule("true", "Fallback", Source.SOURCE_UNSPECIFIED),
      rule("same", "Change", Source.CHANGE_DATABASE),
      rule("same", "Create", Source.CREATE_DATABASE),
      rule("same", "Role", Source.REQUEST_ROLE),
    ];

    expect(
      getApprovalRuleDraftHealthCheck(
        before,
        [...before, rule("same", "Access", Source.REQUEST_ACCESS)],
        4
      )
    ).toEqual({
      warnings: [],
      checkedRules: 5,
      partial: false,
      candidateChecked: true,
    });
  });

  test("compares full raw conditions without whitespace normalization or truncation", () => {
    const prefix = "x".repeat(2100);
    const before = [rule(`${prefix}1`), rule(" true ")];

    expect(
      getApprovalRuleDraftHealthCheck(
        before,
        [...before, rule(`${prefix}2`)],
        2
      ).warnings
    ).toEqual([]);
    expect(
      getApprovalRuleDraftHealthCheck(before, [...before, rule("true")], 2)
        .warnings
    ).toEqual([]);
    expect(
      getApprovalRuleDraftHealthCheck(
        before,
        [...before, rule(`${prefix}1`, "Duplicate")],
        2
      ).warnings
    ).toEqual([
      {
        kind: "duplicate_condition",
        rulePosition: 3,
        earlierRulePosition: 1,
        ruleTitle: "Duplicate",
        earlierRuleTitle: "Approval",
      },
    ]);
  });

  test("checks the fiftieth candidate but explicitly leaves the fifty-first unchecked", () => {
    const before = Array.from({ length: 49 }, (_, index) =>
      rule(`rule${index}`)
    );
    const first50 = [...before, rule("candidate")];

    expect(getApprovalRuleDraftHealthCheck(before, first50, 49)).toEqual({
      warnings: [],
      checkedRules: 50,
      partial: false,
      candidateChecked: true,
    });
    expect(
      getApprovalRuleDraftHealthCheck(first50, [...first50, rule("rule0")], 50)
    ).toEqual({
      warnings: [],
      checkedRules: 50,
      partial: true,
      candidateChecked: false,
    });
  });

  test("does not replace unknown positions with rules beyond the original first fifty", () => {
    const before = Array.from({ length: 49 }, () =>
      rule("", "Unknown", 999 as Source)
    );
    const proposed = [...before, rule("true", "Candidate"), rule("later")];

    expect(getApprovalRuleDraftHealthCheck(before, proposed, 49)).toEqual({
      warnings: [],
      checkedRules: 1,
      partial: true,
      candidateChecked: true,
    });
  });

  test("marks unknown candidate sources unchecked and preserves global positions", () => {
    const before = [rule("true", "Unknown", 999 as Source), rule("same")];

    expect(
      getApprovalRuleDraftHealthCheck(
        before,
        [...before, rule("same", "Candidate")],
        2
      )
    ).toMatchObject({
      warnings: [
        {
          kind: "duplicate_condition",
          rulePosition: 3,
          earlierRulePosition: 2,
        },
      ],
      checkedRules: 2,
      partial: true,
      candidateChecked: true,
    });
    expect(
      getApprovalRuleDraftHealthCheck(
        [],
        [rule("true", "Unknown", 999 as Source)],
        0
      )
    ).toEqual({
      warnings: [],
      checkedRules: 0,
      partial: true,
      candidateChecked: false,
    });
  });

  test("bounds both proposed titles without adding CEL or baseline evidence", () => {
    const title = "T".repeat(700);
    const before = [rule("private_condition", title)];
    const proposed = [...before, rule("private_condition", title)];

    const result = getApprovalRuleDraftHealthCheck(before, proposed, 1);

    expect(result.warnings).toEqual([
      {
        kind: "duplicate_condition",
        rulePosition: 2,
        earlierRulePosition: 1,
        ruleTitle: "T".repeat(500),
        earlierRuleTitle: "T".repeat(500),
      },
    ]);
    expect(JSON.stringify(result)).not.toContain("private_condition");
    expect(result).not.toHaveProperty("baseline");
  });

  test("preserves immutable input arrays and their rules", () => {
    const before = Object.freeze([rule("same", "Original")]);
    const proposed = Object.freeze([...before, rule("same", "Candidate")]);
    const savedBefore = structuredClone(before);
    const savedProposed = structuredClone(proposed);

    getApprovalRuleDraftHealthCheck(before, proposed, 1);
    checkApprovalConfigurationHealth(before);

    expect(before).toEqual(savedBefore);
    expect(proposed).toEqual(savedProposed);
  });
});
