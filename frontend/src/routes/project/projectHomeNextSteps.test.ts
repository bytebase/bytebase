import { describe, expect, test } from "vitest";
import { getProjectHomeNextSteps } from "./projectHomeNextSteps";

const input = {
  database: "empty" as const,
  instance: "empty" as const,
  projectInstance: "empty" as const,
  transferableDatabase: "empty" as const,
  change: "not-started" as const,
  membership: "solo" as const,
  isDefault: false,
  canConnectInstance: true,
  canTransferDatabases: true,
  canCreateDatabase: true,
  canManageMembers: true,
};

describe("getProjectHomeNextSteps", () => {
  test("connects an instance first in a new project", () => {
    expect(getProjectHomeNextSteps(input)).toEqual(["connect", "members"]);
  });

  test("creates a database when a usable instance exists", () => {
    expect(
      getProjectHomeNextSteps({
        ...input,
        instance: "present",
        projectInstance: "present",
      })
    ).toEqual(["createDatabase", "members"]);
  });

  test("offers transfer first and creation second for unassigned databases", () => {
    expect(
      getProjectHomeNextSteps({
        ...input,
        instance: "present",
        projectInstance: "present",
        transferableDatabase: "present",
      })
    ).toEqual(["transferDatabases", "createDatabase", "members"]);
  });

  test("offers transfer without instance-list access when unassigned databases exist", () => {
    expect(
      getProjectHomeNextSteps({
        ...input,
        instance: "unknown",
        projectInstance: "unknown",
        transferableDatabase: "present",
        canCreateDatabase: false,
      })
    ).toEqual(["transferDatabases", "members"]);
  });

  test("waits for transfer discovery before choosing the primary action", () => {
    expect(
      getProjectHomeNextSteps({
        ...input,
        instance: "present",
        transferableDatabase: "loading",
      })
    ).toEqual(["members"]);
  });

  test("falls back to creation when transfer is unavailable", () => {
    expect(
      getProjectHomeNextSteps({
        ...input,
        instance: "present",
        projectInstance: "present",
        transferableDatabase: "present",
        canTransferDatabases: false,
      })
    ).toEqual(["createDatabase", "members"]);
    expect(
      getProjectHomeNextSteps({
        ...input,
        instance: "present",
        projectInstance: "present",
        transferableDatabase: "unknown",
      })
    ).toEqual(["createDatabase", "members"]);
  });

  test("keeps membership setup available while resource state is uncertain", () => {
    expect(
      getProjectHomeNextSteps({
        ...input,
        instance: "unknown",
        projectInstance: "unknown",
      })
    ).toEqual(["members"]);
    expect(getProjectHomeNextSteps({ ...input, database: "unknown" })).toEqual([
      "members",
    ]);
  });

  test.each(["not-started", "proposed", "unknown"] as const)(
    "keeps only optional membership setup when database work is %s",
    (change) => {
      expect(
        getProjectHomeNextSteps({
          ...input,
          database: "present",
          change,
        })
      ).toEqual(["members"]);
    }
  );

  test("waits for initial discovery before showing membership setup", () => {
    expect(getProjectHomeNextSteps({ ...input, database: "loading" })).toEqual(
      []
    );
    expect(
      getProjectHomeNextSteps({
        ...input,
        database: "present",
        change: "loading",
      })
    ).toEqual([]);
  });

  test.each(["has-collaborators", "unknown"] as const)(
    "does not duplicate Query or Database Change commands when membership is %s",
    (membership) => {
      expect(
        getProjectHomeNextSteps({
          ...input,
          database: "present",
          membership,
        })
      ).toEqual([]);
    }
  );

  test("hides setup after the first database-change rollout", () => {
    expect(
      getProjectHomeNextSteps({
        ...input,
        database: "present",
        change: "rolled-out",
      })
    ).toEqual([]);
  });

  test("does not show an action the member cannot take", () => {
    expect(
      getProjectHomeNextSteps({
        ...input,
        canConnectInstance: false,
        canManageMembers: false,
      })
    ).toEqual([]);
    expect(
      getProjectHomeNextSteps({
        ...input,
        database: "present",
        canManageMembers: false,
      })
    ).toEqual([]);
  });

  test("does not show project setup on the default project", () => {
    expect(getProjectHomeNextSteps({ ...input, isDefault: true })).toEqual([]);
  });
});
