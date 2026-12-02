// @vitest-environment node
import { describe, expect, test } from "vitest";
import { maskingDraftSetupInstruction } from "../maskingDraftWorkflow";
import { skill as databaseChangeSkill } from "./databaseChange";
import { skill as grantPermissionSkill } from "./grantPermission";
import {
  getMaskingSkillGuidance,
  getSkill,
  type MaskingSkillSection,
  resolveSkill,
} from "./index";
import { skill as querySkill } from "./query";

describe("resolveSkill", () => {
  test("discovers and loads the standalone just-in-time workflow", () => {
    const list = resolveSkill({});
    expect(list.kind).toBe("listed");
    if (list.kind !== "listed") throw new Error("Expected skill list");
    const names = [...list.content.matchAll(/^- \*\*([^*]+)\*\*:/gm)].map(
      (match) => match[1]
    );
    expect(names).toContain("just-in-time");

    const result = resolveSkill({ name: "just-in-time" });
    expect(result).toMatchObject({ kind: "loaded", name: "just-in-time" });
    if (result.kind !== "loaded") throw new Error("Expected loaded skill");
    expect(result.section).toBeUndefined();
    expect(result.content.length).toBeGreaterThan(0);
    expect(getSkill({ name: "just-in-time" })).toBe(result.content);
  });

  test("rejects a section on the standalone just-in-time workflow", () => {
    expect(resolveSkill({ name: "just-in-time", section: "overview" })).toEqual(
      {
        kind: "error",
        message: 'Skill "just-in-time" does not support sections.',
      }
    );
  });

  test("defaults masking loads to a bounded discoverable overview", () => {
    const result = resolveSkill({ name: "data-masking" });
    expect(result).toMatchObject({
      kind: "loaded",
      name: "data-masking",
      section: "overview",
    });
    if (result.kind !== "loaded") throw new Error("Expected loaded skill");
    expect(result.content.length).toBeLessThanOrEqual(8000);
    expect(result.content).toContain('section="rule"');
    expect(result.content).toContain('section="exemption"');
    expect(result.content).toContain('section="semantic-type"');
    expect(result.content).not.toContain(maskingDraftSetupInstruction);
    expect(getSkill({ name: "data-masking" })).toBe(result.content);
  });

  test("routes actionable masking questions from overview into the draft workflow", () => {
    const guidance = getSkill({ name: "data-masking" });

    expect(guidance).toContain('including "how to mask ..."');
    expect(guidance).toContain(
      'get_skill(name="data-masking", section="rule")'
    );
    expect(guidance).toContain(
      "If eligible, missing scope/parameters require clarification before done"
    );
    expect(guidance).toContain(
      "Conceptual/effect-only questions can remain explanatory"
    );
  });

  test("resumes setup from fresh entitlement without requiring catalog scope first", () => {
    const guidance = getSkill({ name: "data-masking" });

    expect(guidance).toContain(
      "This turn's refreshed evidence supersedes historical blockers"
    );
    expect(guidance).toContain(
      "a changed plan is not proof the earlier evidence was wrong"
    );
    expect(guidance).toContain(
      "catalogMasking scope-unverified must not block global-rule scope questions"
    );
    expect(guidance).toContain(
      "When eligibility becomes available, continue setup"
    );
  });

  test.each(["rule", "exemption", "semantic-type"] as const)(
    "loads %s with overview safety guidance exactly once",
    (section) => {
      const result = resolveSkill({ name: "data-masking", section });
      expect(result).toMatchObject({ kind: "loaded", section });
      if (result.kind !== "loaded") throw new Error("Expected loaded skill");
      expect(result.content).toBe(getMaskingSkillGuidance([section]));
      expect(result.content.match(/# Data Masking Overview/g)).toHaveLength(1);
      expect(result.content).toContain("Never query or read real row values");
    }
  );

  test("deduplicates dependency closure in registry order", () => {
    expect(getMaskingSkillGuidance([])).toBe("");
    expect(
      getMaskingSkillGuidance(["exemption", "rule", "overview", "rule"])
    ).toBe(getMaskingSkillGuidance(["rule", "exemption"]));
    const all = getMaskingSkillGuidance(["semantic-type", "rule", "exemption"]);
    for (const heading of [
      "# Data Masking Overview",
      "## Global Masking Rules",
      "## Project Masking Exemptions",
      "## Semantic Type Drafts",
    ]) {
      expect(all.split(heading)).toHaveLength(2);
    }
    expect(all.split(maskingDraftSetupInstruction)).toHaveLength(2);
  });

  test.each([querySkill, databaseChangeSkill, grantPermissionSkill])(
    "preserves $name content without masking activation",
    (skill) => {
      expect(resolveSkill({ name: skill.name })).toEqual({
        kind: "loaded",
        name: skill.name,
        content: skill.content,
      });
      expect(getSkill({ name: skill.name })).toBe(skill.content);
      expect(
        resolveSkill({ name: skill.name, section: "overview" })
      ).toMatchObject({ kind: "error" });
    }
  );

  test("returns typed list and input errors without loading guidance", () => {
    expect(resolveSkill({})).toMatchObject({ kind: "listed" });
    for (const args of [
      { name: "missing" },
      { section: "rule" as const },
      { name: "data-masking", section: "missing" as MaskingSkillSection },
      { name: "data-masking", section: "toString" as MaskingSkillSection },
      {
        name: "data-masking",
        section: null as unknown as MaskingSkillSection,
      },
      {
        name: "data-masking",
        section: ["rule"] as unknown as MaskingSkillSection,
      },
    ]) {
      const result = resolveSkill(args);
      expect(result).toMatchObject({ kind: "error" });
      if (result.kind !== "error") throw new Error("Expected error");
      expect(getSkill(args)).toBe(result.message);
    }
  });
});

describe("getSkill", () => {
  test.each(["query", "just-in-time"])(
    "%s waits for chat confirmation before starting denied-query recovery",
    (name) => {
      const guidance = getSkill({ name });
      expect(guidance).toContain("Request temporary access");
      expect(guidance).toContain('ask_user(kind="confirm"');
      expect(guidance).toContain("Wait for response.confirmed");
      expect(guidance).toContain(
        "Do not prepare_access_grant_draft before confirmation"
      );
      expect(guidance).toContain(
        'load get_skill(name="just-in-time") and follow its normal workflow'
      );
      expect(guidance).toContain("explicitly requested an Access Grant");
      expect(guidance).toContain("Network errors, invalid SQL");
      expect(guidance).toContain("If declined, stop");
    }
  );

  test("requires member-selected future expiration instead of a fixed date", () => {
    const guidance = getSkill({ name: "grant-permission" });
    expect(guidance).toContain("explicitly selected by the member");
    expect(guidance).toContain("Never invent a duration or expiration.");
    expect(
      guidance.match(/timestamp\('\{member-selected-future-instant\}'\)/g)
    ).toHaveLength(2);
    expect(guidance).not.toMatch(/timestamp\('\d{4}-\d{2}-\d{2}T/);
  });

  test("keeps specialized guidance out of unrelated section loads", () => {
    const overview = getSkill({ name: "data-masking" });
    const rule = getSkill({ name: "data-masking", section: "rule" });
    const exemption = getSkill({ name: "data-masking", section: "exemption" });
    const semanticType = getSkill({
      name: "data-masking",
      section: "semantic-type",
    });
    expect(overview).not.toContain("## Global Masking Rules");
    expect(rule).not.toContain("## Project Masking Exemptions");
    expect(rule).not.toContain("## Semantic Type Drafts");
    expect(exemption).not.toContain("## Global Masking Rules");
    expect(semanticType).not.toContain("## Project Masking Exemptions");
  });

  test("keeps rule selectors, batch saves, and source revisions bounded", () => {
    const guidance = getSkill({ name: "data-masking", section: "rule" });
    for (const invariant of [
      "selector-compatible CEL",
      "never lowerAscii(), transformed receivers, arbitrary functions",
      "Runtime independently adds verified project/database constraints",
      "prepare ALL confirmed requirements together in one batch",
      "one successful save is not evidence all requested rules saved",
      "current editor session/revision",
      "changed fields require fresh review, not overwrite",
      "Never navigate away from an unrelated editor",
      "Only CREATE supports full-rule preparation and Apply to draft",
    ]) {
      expect(guidance).toContain(invariant);
    }
  });

  test("retains named columns across masking scope and method clarification", () => {
    const guidance = getSkill({ name: "data-masking", section: "rule" });

    expect(guidance).toContain(
      '"mask email" supplies resource.column_name == "email"'
    );
    expect(guidance).toContain(
      "Preserve named columns through scope/algorithm questions"
    );
    expect(guidance).toContain(
      "Do not ask exact-name versus another pattern merely because broader matches are possible"
    );
    expect(guidance).toContain(
      "Clarify genuinely ambiguous categories, conflicting column identities, or unresolved table breadth"
    );
    expect(guidance).toContain(
      "Never infer suffix, case-insensitive, or semantic-type matching"
    );
    expect(guidance).toContain(
      "ambiguous between a column-name and a semantic-type predicate"
    );
  });

  test("keeps exemption member, expiry, selector, and unsaved-form boundaries", () => {
    const guidance = getSkill({ name: "data-masking", section: "exemption" });
    for (const invariant of [
      "Use self for the current authenticated member",
      "Never offer workspace scope for a project exemption",
      "Never automatically modify, narrow, revoke, or replace an existing exemption",
      "does not grant query access by itself",
      "Do not copy global-rule CEL",
      "fresh currentTime (UTC ISO)",
      "expirationTimestamp",
      "IANA time zones",
      "daylight-saving ambiguous times",
      "source identity, and revision",
      "only Grant Exemption saves",
    ]) {
      expect(guidance).toContain(invariant);
    }
  });

  test("keeps new semantic types synthetic, exact, and separately saved", () => {
    const guidance = getSkill({
      name: "data-masking",
      section: "semantic-type",
    });
    for (const invariant of [
      "missing requested type must not be replaced",
      "it has no algorithm, so never ask for masking parameters",
      "Built-in bb.* types are read-only",
      "prepare_semantic_type_draft({title,description?})",
      "never replaces an active create/edit form or saves",
      "Do not prepare a rule referencing the new type before its save is verified",
      "Creation does not tag columns, mask anything",
      "A new type tags no columns",
    ]) {
      expect(guidance).toContain(invariant);
    }
  });

  test("uses the complete permission-aware runtime semantic type and scope choices", () => {
    const guidance = getSkill({ name: "data-masking", section: "rule" });
    expect(guidance).toContain("ask_masking_semantic_type()");
    expect(guidance).toContain("lists all types from fresh catalog tags");
    expect(guidance).toContain("Do not rank, filter, deduplicate, or invent");
    expect(guidance).toContain("When the masking algorithm is unresolved");
    expect(guidance).toContain("ask_masking_rule_scope");
    expect(guidance).toContain(
      "choose-project collects its project candidate inline in response.input"
    );
    expect(guidance).toContain(
      "call ask_masking_rule_scope again with the verified canonical project"
    );
    expect(guidance).toContain("only when that input is missing or ambiguous");
    expect(guidance).toContain(
      "a scope selection is not approval to write or save"
    );
    expect(guidance).not.toContain(
      'scope with ask_user(kind="choose", resourceKind="none")'
    );
  });

  test("prepares a new custom type before continuing the original rule after verified save", () => {
    const guidance = getSkill({
      name: "data-masking",
      section: "semantic-type",
    });
    expect(guidance).toContain("prepare_semantic_type_draft");
    expect(guidance).toContain("Duplicate titles are allowed");
    expect(guidance).toContain("Open semantic type draft");
    expect(guidance).toContain("verify its actual saved ID");
    expect(guidance).toContain("semanticTypeId");
    expect(guidance).toContain("resume the original confirmed task");
    expect(guidance).not.toContain(
      "Create a custom semantic type only if another algorithm or configuration is needed"
    );
  });

  test("discovers masking setup guidance without requiring a masking page", () => {
    expect(getSkill({})).toContain("**data-masking**");
    expect(getSkill({})).toContain("step-by-step");
  });

  test("loads goal-driven masking guidance with optional setup paths", () => {
    const guidance = getSkill({ name: "data-masking" });

    expect(guidance).toContain("get_masking_overview");
    expect(guidance).toContain("workspace or project chat");
    expect(guidance).toContain("target audience");
    expect(guidance).toContain("desired visibility");
    expect(guidance).toContain("existing semantic type");
    expect(guidance).toContain("Rules on tags match only tagged columns");
    expect(guidance).toContain("Name-based rules need no tags");
    expect(guidance).toContain("Exemptions are optional");
    expect(guidance).toContain("one actionable step at a time");
  });

  test("uses the dedicated runtime-owned project exemption scope question", () => {
    const guidance = getSkill({ name: "data-masking", section: "exemption" });

    expect(guidance).toContain(
      "call ask_masking_exemption_scope({project?,database?})"
    );
    expect(guidance).toContain("pass its canonical name in a workspace chat");
    expect(guidance).toContain("Do not pass a question, options, or a default");
    expect(guidance).toContain("runtime supplies the localized scope question");
    expect(guidance).toContain("wait for Reply");
    expect(guidance).toContain("never auto-submit or write");
    expect(guidance).not.toContain('purpose="masking-exemption-scope"');
  });

  test("keeps exemption expiration and member questions on generic ask_user", () => {
    const guidance = getSkill({ name: "data-masking", section: "exemption" });

    expect(guidance).toContain(
      "For expiration and member questions, use ask_user without purpose"
    );
    expect(guidance).toContain(
      "Do not use ask_masking_exemption_scope for ordinary questions"
    );
  });

  test("offers expiration choices and reuses confirmed expiry", () => {
    const guidance = getSkill({ name: "data-masking", section: "exemption" });

    expect(guidance).toContain('ask_user(kind="choose", resourceKind="none")');
    for (const label of [
      "In 1 hour",
      "In 24 hours",
      "Choose a date and time",
      "No expiration",
    ]) {
      expect(guidance).toContain(label);
    }
    expect(guidance).toContain("Leave all options unselected");
    expect(guidance).toContain(
      "If the member selects the custom date/time option"
    );
    expect(guidance).toContain("Reuse an already explicit expiration");
    expect(guidance).toContain("fresh currentTime");
  });

  test("limits permission blockers to dependent steps and reports exact scope", () => {
    const guidance = getSkill({ name: "data-masking" });

    expect(guidance).toContain("allowed, denied, unknown, and needs-scope");
    expect(guidance).toContain("read and configure");
    expect(guidance).toContain("exact missing permissions and resource scope");
    expect(guidance).toContain("Block only that step and its dependent steps");
    expect(guidance).toContain("independent allowed steps");
    expect(guidance).toContain(
      "unavailable facet is not proof of permission denial"
    );
    expect(guidance).toContain("not a broad administrator role");
    expect(guidance).toContain("Re-read get_masking_overview");
  });

  test("explains first-match rules and that tags alone never mask", () => {
    const guidance = getSkill({ name: "data-masking" });

    expect(guidance).toContain(
      "Catalog tags describe data and never mask by themselves"
    );
    expect(guidance).toContain("the first match applies its algorithm");
    expect(guidance).toContain("no match or Reveal leaves values unmasked");
    expect(guidance).toContain(
      "Tagging catalog columns never masks them by itself"
    );
    expect(guidance).toContain(
      "effective as the highest on the column, table, schema, or database"
    );
    expect(guidance).toContain(
      "If global rule evidence is unavailable, explain that the effect remains unverified"
    );
    expect(guidance).not.toContain("direct catalog assignment");
  });

  test("marks setup ready only with verified permissions, features, and prerequisite configuration", () => {
    const guidance = getSkill({ name: "data-masking" });

    expect(guidance).toContain("Mark a setup step ready only when");
    expect(guidance).toContain(
      "applicable read and configure checks are allowed"
    );
    expect(guidance).toContain(
      "necessary current and prerequisite configuration facets are available"
    );
    expect(guidance).toContain("relevant feature is available");
    expect(guidance).toContain(
      "conditional requirements when their conditions apply"
    );
    expect(guidance).toContain(
      "missing permissions or an unavailable feature as blocked"
    );
    expect(guidance).toContain(
      "unknown permissions, features, or unreadable prerequisite state as unverified"
    );
    expect(guidance).toContain("view-only destination");
  });

  test.each(["overview", "rule", "exemption", "semantic-type"] as const)(
    "includes subscription evidence and blocked handoff guidance for %s",
    (section) => {
      const guidance = getMaskingSkillGuidance([section]);

      expect(guidance).toContain("setup.subscription");
      expect(guidance).toContain("setup.featureRequirements");
      expect(guidance).toContain("planTitle");
      expect(guidance).toContain("minimumPlanTitle");
      expect(guidance).toContain("plan-does-not-include-feature");
      expect(guidance).toContain("subscription-expired");
      expect(guidance).toContain("instance-license-required");
      expect(guidance).toContain("subscription-unverified");
      expect(guidance).toContain("scope-unverified needs scope, not upgrade");
      expect(guidance).toContain("do not ask dependent setup questions");
      expect(guidance).toContain("do not offer dependent draft actions");
      expect(guidance).toContain("Never assume trial eligibility");
    }
  );

  test("keeps saved policy changes member-owned and previews illustrative", () => {
    const guidance = getSkill({ name: "data-masking" });

    expect(guidance).toContain("Do not write saved masking policy");
    expect(guidance).toContain("Never modify masking rules");
    expect(guidance).toContain("database catalog tags");
    expect(guidance).toContain("Never query or read real row values");
    expect(guidance).toContain("synthetic values");
    expect(guidance).toContain(
      "A value no longer than prefix plus suffix is replaced whole"
    );
    expect(guidance).toContain(
      "exact target returned by get_masking_overview in this turn"
    );
    expect(guidance).toContain("only after the member clicks");
    expect(guidance).toContain("does not prove a setting was saved");
  });

  test("offers prepared drafts without delegating runtime IDs to the model", () => {
    const guidance = getSkill({ name: "data-masking", section: "rule" });

    expect(guidance).toContain(
      "runtime supplies the latest eligible current-run masking draft action"
    );
    expect(guidance).toContain("do not need to repeat its opaque draft ID");
    expect(guidance).toContain("Never open, apply, or save automatically");
    expect(guidance).toContain(
      "After a resumed run or source change, read the current form and prepare again"
    );
    expect(guidance).toContain("Do not add a competing Open settings action");
    expect(guidance).not.toContain(
      'Return {"kind":"draft-masking-rule","draftId":"the exact returned draftId"}'
    );
  });

  test("makes ready new-rule setup draft-first instead of a manual-entry fallback", () => {
    const guidance = getSkill({ name: "data-masking", section: "rule" });

    expect(guidance).toContain(maskingDraftSetupInstruction);
    expect(guidance).toContain(
      "the normal next step is a prepared draft, not manual field-entry instructions"
    );
    expect(guidance).toContain(
      "Select Open rule draft to open the filled form"
    );
    expect(guidance).toContain(
      "Manual instructions only when explicitly requested"
    );
    expect(guidance).toContain(
      "Do not substitute manual instructions for an eligible prepared draft"
    );
    expect(guidance).toContain(
      "If preparation fails, explain the exact reason"
    );
    expect(guidance).not.toContain("prefer preparing its actual unsaved form");
  });

  test("distinguishes existing-rule review from new-rule draft refinement", () => {
    const guidance = getSkill({ name: "data-masking", section: "rule" });

    expect(guidance).toContain("inspect its mode before proposing changes");
    expect(guidance).toContain("EDIT is review-only for an existing rule");
    expect(guidance).toContain(
      "Never prepare or apply a full-rule replacement in EDIT"
    );
    expect(guidance).toContain("In CREATE mode only");
    expect(guidance).toContain("current unsaved values, not saved policy");
  });
});
