// @vitest-environment node
import { beforeEach, describe, expect, test, vi } from "vitest";
import { Engine } from "@/types/proto-es/v1/common_pb";
import { resolveQueryMaskingEligibility } from "./queryMaskingEligibility";

const mocks = vi.hoisted(() => ({
  getMaskingSetup: vi.fn(),
  databasesByName: {} as Record<string, unknown>,
}));
vi.mock("./tools/maskingSetup", () => ({
  getMaskingSetup: mocks.getMaskingSetup,
}));
vi.mock("@/stores/app", () => ({
  useAppStore: {
    getState: () => ({ databasesByName: mocks.databasesByName }),
  },
}));

const workspaceName = "workspaces/example";
const database = "instances/primary/databases/app";
const allowedSetup = () => ({
  features: { masking: "available" },
  steps: [
    {
      id: "global-masking",
      configure: { status: "allowed" },
      readAccess: { status: "allowed" },
    },
    { id: "semantic-types", readAccess: { status: "allowed" } },
  ],
});

beforeEach(() => {
  vi.resetAllMocks();
  mocks.databasesByName = {};
  mocks.getMaskingSetup.mockResolvedValue(allowedSetup());
});

describe("resolveQueryMaskingEligibility", () => {
  test.each([
    "",
    "workspaces/",
    "projects/example",
    "workspaces/-",
    "workspaces/example/other",
  ])(
    "does not refresh eligibility for an invalid workspace: %s",
    async (workspace) => {
      expect(await resolveQueryMaskingEligibility(workspace, database)).toEqual(
        {
          database,
          allowed: false,
        }
      );
      expect(mocks.getMaskingSetup).not.toHaveBeenCalled();
    }
  );

  test("allows discovery without masking-policy, semantic-type, or project facets", async () => {
    mocks.getMaskingSetup.mockResolvedValue({
      ...allowedSetup(),
      steps: allowedSetup().steps.filter(
        (step) => step.id !== "semantic-types"
      ),
    });
    expect(
      await resolveQueryMaskingEligibility(workspaceName, database)
    ).toEqual({
      database,
      allowed: true,
    });
    expect(mocks.getMaskingSetup).toHaveBeenCalledExactlyOnceWith({
      workspaceName,
    });
  });

  test.each(["unknown", "unavailable", undefined])(
    "omits discovery when the masking feature is %s",
    async (masking) => {
      mocks.getMaskingSetup.mockResolvedValue({
        ...allowedSetup(),
        features: { masking },
      });
      expect(
        await resolveQueryMaskingEligibility(workspaceName, database)
      ).toEqual({
        database,
        allowed: false,
      });
    }
  );

  test.each([
    { step: "global-masking", access: "configure" },
    { step: "global-masking", access: "readAccess" },
  ])("requires positive $step $access evidence", async ({ step, access }) => {
    for (const status of ["denied", "unknown", "needs-scope", undefined]) {
      const setup = allowedSetup();
      mocks.getMaskingSetup.mockResolvedValue({
        ...setup,
        steps: setup.steps.map((candidate) =>
          candidate.id === step
            ? { ...candidate, [access]: { status } }
            : candidate
        ),
      });
      expect(
        await resolveQueryMaskingEligibility(workspaceName, database)
      ).toEqual({
        database,
        allowed: false,
      });
    }
  });

  test("omits discovery when the global-masking step is missing", async () => {
    const setup = allowedSetup();
    mocks.getMaskingSetup.mockResolvedValue({
      ...setup,
      steps: setup.steps.filter((step) => step.id !== "global-masking"),
    });
    expect(
      await resolveQueryMaskingEligibility(workspaceName, database)
    ).toEqual({
      database,
      allowed: false,
    });
  });

  test.each(["denied", "unknown", "needs-scope"])(
    "does not require semantic-type read access (%s) for v1.1 rules",
    async (status) => {
      const setup = allowedSetup();
      mocks.getMaskingSetup.mockResolvedValue({
        ...setup,
        steps: setup.steps.map((step) =>
          step.id === "semantic-types"
            ? { ...step, readAccess: { status } }
            : step
        ),
      });
      expect(
        await resolveQueryMaskingEligibility(workspaceName, database)
      ).toEqual({ database, allowed: true });
    }
  );

  test.each([Engine.REDIS, Engine.CLICKHOUSE, Engine.STARROCKS])(
    "omits discovery for a cached database whose engine %s cannot mask",
    async (engine) => {
      mocks.databasesByName[database] = {
        name: database,
        instanceResource: { engine },
      };
      expect(
        await resolveQueryMaskingEligibility(workspaceName, database)
      ).toEqual({ database, allowed: false });
      expect(mocks.getMaskingSetup).not.toHaveBeenCalled();
    }
  );

  test.each([Engine.POSTGRES, Engine.MONGODB, Engine.ENGINE_UNSPECIFIED])(
    "allows discovery for a cached database with engine %s",
    async (engine) => {
      mocks.databasesByName[database] = {
        name: database,
        instanceResource: { engine },
      };
      expect(
        await resolveQueryMaskingEligibility(workspaceName, database)
      ).toEqual({ database, allowed: true });
    }
  );

  test.each([undefined, null, {}, { features: {}, steps: [] }])(
    "fails closed for incomplete setup evidence: %j",
    async (setup) => {
      mocks.getMaskingSetup.mockResolvedValue(setup);
      expect(
        await resolveQueryMaskingEligibility(workspaceName, database)
      ).toEqual({
        database,
        allowed: false,
      });
    }
  );

  test("fails closed when eligibility refresh rejects", async () => {
    mocks.getMaskingSetup.mockRejectedValue(new Error("refresh failed"));
    expect(
      await resolveQueryMaskingEligibility(workspaceName, database)
    ).toEqual({
      database,
      allowed: false,
    });
  });
});
