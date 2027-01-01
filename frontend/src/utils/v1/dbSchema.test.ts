import { create } from "@bufbuild/protobuf";
import { describe, expect, test } from "vitest";
import {
  TriggerMetadataSchema,
  ViewMetadataSchema,
} from "@/types/proto-es/v1/database_service_pb";
import { triggerSource, viewSource } from "./dbSchema";

describe("triggerSource", () => {
  test("states when a trigger fires above its body", () => {
    const trigger = create(TriggerMetadataSchema, {
      name: "audit",
      timing: "AFTER",
      event: "UPDATE OF a, b",
      level: "ROW",
      condition: "old.a IS DISTINCT FROM new.a\nAND new.b > 0",
      referencing: "OLD TABLE AS o",
      clauses: ["DEFERRABLE INITIALLY DEFERRED"],
      enableMode: "ALWAYS",
      body: "EXECUTE FUNCTION audit()",
    });
    expect(triggerSource(trigger)).toBe(
      [
        "-- AFTER UPDATE OF a, b",
        "-- REFERENCING OLD TABLE AS o",
        "-- FOR EACH ROW",
        "-- WHEN (old.a IS DISTINCT FROM new.a",
        "-- AND new.b > 0)",
        "-- DEFERRABLE INITIALLY DEFERRED",
        "-- ENABLE ALWAYS",
        "EXECUTE FUNCTION audit()",
      ].join("\n")
    );
  });

  test("states that a trigger is disabled", () => {
    const trigger = create(TriggerMetadataSchema, {
      timing: "BEFORE",
      event: "INSERT",
      level: "STATEMENT",
      disabled: true,
      body: "EXECUTE FUNCTION f()",
    });
    expect(triggerSource(trigger)).toContain("\n-- DISABLED\n");
  });

  test("keeps the whole statement an older sync stored", () => {
    const body = "CREATE TRIGGER audit AFTER UPDATE ON t EXECUTE FUNCTION f()";
    expect(
      triggerSource(
        create(TriggerMetadataSchema, {
          timing: "AFTER",
          event: "UPDATE",
          body,
        })
      )
    ).toBe(body);
  });
});

describe("viewSource", () => {
  test("returns the definition", () => {
    expect(
      viewSource(create(ViewMetadataSchema, { definition: "SELECT 1" }))
    ).toBe("SELECT 1");
  });

  test("writes the command creating a MongoDB view", () => {
    const view = create(ViewMetadataSchema, {
      name: "adults",
      mongodb: { viewOn: "users", pipeline: '[{"$match":{"age":18}}]' },
    });
    expect(viewSource(view)).toBe(
      'db.createView("adults", "users", [{"$match":{"age":18}}])'
    );
    view.mongodb!.options = '{"collation":{"locale":"fr"}}';
    expect(viewSource(view)).toBe(
      'db.createView("adults", "users", [{"$match":{"age":18}}], {"collation":{"locale":"fr"}})'
    );
  });
});
