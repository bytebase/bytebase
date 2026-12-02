// @vitest-environment node
import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { silentContextKey } from "@/api/context-key";
import { State } from "@/types/proto-es/v1/common_pb";
import { MaskingAlgorithm_InnerOuterMask_MaskType } from "@/types/proto-es/v1/org_policy_service_pb";
import {
  type CatalogTagSettingSchema,
  SettingSchema,
} from "@/types/proto-es/v1/setting_service_pb";
import type { AgentPageResource } from "../chatContext";
import { createMaskingOverviewTool } from "./maskingOverview";

const mocks = vi.hoisted(() => ({
  getDatabase: vi.fn(),
  getDatabaseCatalog: vi.fn(),
  getPolicy: vi.fn(),
  getSetting: vi.fn(),
  getProject: vi.fn(),
  getMaskingSetup: vi.fn(),
}));

vi.mock("./maskingSetup", () => ({ getMaskingSetup: mocks.getMaskingSetup }));

vi.mock("@/api", () => ({
  databaseCatalogServiceClientConnect: {
    getDatabaseCatalog: mocks.getDatabaseCatalog,
  },
  databaseServiceClientConnect: { getDatabase: mocks.getDatabase },
  orgPolicyServiceClientConnect: { getPolicy: mocks.getPolicy },
  settingServiceClientConnect: { getSetting: mocks.getSetting },
  projectServiceClientConnect: { getProject: mocks.getProject },
}));

import {
  DatabaseCatalogSchema,
  GetDatabaseCatalogRequestSchema,
  ObjectSchema_Type,
  ObjectSchemaSchema,
} from "@/types/proto-es/v1/database_catalog_service_pb";
import {
  DatabaseSchema$,
  GetDatabaseRequestSchema,
} from "@/types/proto-es/v1/database_service_pb";
import { InstanceResourceSchema } from "@/types/proto-es/v1/instance_service_pb";

const catalogTags = (
  value: MessageInitShape<typeof CatalogTagSettingSchema> = {}
) =>
  create(SettingSchema, {
    name: "settings/CATALOG_TAGS",
    value: {
      value: {
        case: "catalogTags",
        value: {
          semanticTypes: [
            { id: "bb.email", title: "Email" },
            { id: "bb.phone", title: "Phone" },
          ],
          levels: [
            { level: 1, title: "Level 1" },
            { level: 2, title: "Level 2" },
          ],
          ...value,
        },
      },
    },
  });

describe("masking overview", () => {
  beforeEach(() => {
    mocks.getDatabase.mockReset();
    mocks.getDatabaseCatalog.mockReset();
    mocks.getPolicy.mockReset();
    mocks.getSetting.mockReset();
    mocks.getProject
      .mockReset()
      .mockImplementation(async ({ name }) => ({ name, state: State.ACTIVE }));
    mocks.getMaskingSetup.mockReset().mockResolvedValue({ steps: [] });
  });

  test("reports fresh UTC time when each overview read completes", async () => {
    vi.useFakeTimers({ toFake: ["Date"] });
    try {
      vi.setSystemTime("2030-03-12T08:00:00.000Z");
      const overview = createMaskingOverviewTool({
        context: "workspaces/default",
      });
      vi.setSystemTime("2030-03-12T08:05:00.000Z");
      mocks.getMaskingSetup.mockImplementationOnce(async () => {
        vi.setSystemTime("2030-03-12T08:05:30.000Z");
        return { steps: [] };
      });

      expect(JSON.parse(await overview()).currentTime).toBe(
        "2030-03-12T08:05:30.000Z"
      );

      vi.setSystemTime("2030-03-12T09:06:00.000Z");
      expect(JSON.parse(await overview()).currentTime).toBe(
        "2030-03-12T09:06:00.000Z"
      );
    } finally {
      vi.useRealTimers();
    }
  });

  test.each(["Asia/Shanghai", "America/New_York"])(
    "reports the browser IANA time zone %s without changing UTC time",
    async (timeZone) => {
      const options = Intl.DateTimeFormat().resolvedOptions();
      const resolvedOptions = vi
        .spyOn(Intl.DateTimeFormat.prototype, "resolvedOptions")
        .mockReturnValue({ ...options, timeZone });
      vi.useFakeTimers({ toFake: ["Date"] });
      try {
        vi.setSystemTime("2030-03-12T08:05:30.000Z");
        const result = JSON.parse(
          await createMaskingOverviewTool({
            context: "workspaces/default",
          })()
        );

        expect(result.timeZone).toBe(timeZone);
        expect(result.currentTime).toBe("2030-03-12T08:05:30.000Z");
      } finally {
        resolvedOptions.mockRestore();
        vi.useRealTimers();
      }
    }
  );

  test("inspects masking setup from workspace context without a masking page", async () => {
    const result = JSON.parse(
      await createMaskingOverviewTool({
        context: "workspaces/default",
      })()
    );

    expect(result.error).toBeUndefined();
    expect(result.page).toBe("workspace");
    expect(result.setup).toEqual({ steps: [] });
    expect(mocks.getSetting).toHaveBeenCalledTimes(1);
    expect(mocks.getSetting).toHaveBeenCalledWith(
      expect.objectContaining({ name: "settings/CATALOG_TAGS" }),
      expect.anything()
    );
    expect(mocks.getMaskingSetup).toHaveBeenCalledWith({
      workspaceName: "workspaces/default",
      projectName: undefined,
      databaseName: undefined,
    });
  });

  test("includes project exemption guidance from a normal project chat", async () => {
    const result = JSON.parse(
      await createMaskingOverviewTool({
        context: "projects/sample",
        workspaceName: "workspaces/default",
      })()
    );

    expect(result.error).toBeUndefined();
    expect(result.page).toBe("project");
    expect(result.project).toBe("projects/sample");
    expect(mocks.getPolicy).toHaveBeenCalledWith(
      expect.objectContaining({
        name: "projects/sample/policies/MASKING_EXEMPTION",
      }),
      expect.anything()
    );
  });

  test.each(["", " ", " \t\n"])(
    "treats blank optional filters %j as a workspace overview",
    async (blank) => {
      mocks.getSetting.mockResolvedValue(catalogTags());
      const result = JSON.parse(
        await createMaskingOverviewTool({ context: "workspaces/default" })({
          project: blank,
          database: blank,
          semanticTypeId: blank,
        })
      );

      expect(result.error).toBeUndefined();
      expect(result.page).toBe("workspace");
      expect(result.catalogTags).toMatchObject({
        status: "available",
        semanticTypes: [
          expect.objectContaining({ id: "bb.email", builtIn: true }),
          expect.objectContaining({ id: "bb.phone", builtIn: true }),
        ],
      });
      expect(result.catalogTags).not.toHaveProperty("requestedTypeId");
      expect(mocks.getMaskingSetup).toHaveBeenCalledWith({
        workspaceName: "workspaces/default",
        projectName: undefined,
        databaseName: undefined,
      });
    }
  );

  test.each(["bound database", "catalog page"])(
    "blank optional filters preserve project context and the %s",
    async (source) => {
      const project = "projects/sample";
      const database = "instances/primary/databases/app";
      mocks.getDatabase.mockResolvedValue(
        create(DatabaseSchema$, { name: database, project })
      );
      mocks.getDatabaseCatalog.mockResolvedValue(
        create(DatabaseCatalogSchema, { schemas: [] })
      );
      const result = JSON.parse(
        await createMaskingOverviewTool({
          context: project,
          workspaceName: "workspaces/default",
          ...(source === "bound database"
            ? { databaseName: database }
            : {
                page: {
                  kind: "database-catalog" as const,
                  project,
                  names: [database],
                },
              }),
        })({ project: " ", database: "", semanticTypeId: "\t" })
      );

      expect(result.error).toBeUndefined();
      expect(result.project).toBe(project);
      expect(result.catalog).toMatchObject({ status: "available", database });
      expect(mocks.getMaskingSetup).toHaveBeenCalledWith(
        expect.objectContaining({
          projectName: project,
          databaseName: database,
        })
      );
    }
  );

  test("blank database filters do not undo an explicit project-wide selection", async () => {
    const project = "projects/sample";
    const result = JSON.parse(
      await createMaskingOverviewTool({
        context: project,
        workspaceName: "workspaces/default",
        databaseName: "instances/primary/databases/app",
      })({ project, database: " ", semanticTypeId: "" })
    );

    expect(result.error).toBeUndefined();
    expect(result.project).toBe(project);
    expect(result.catalog).toEqual({ status: "not-applicable" });
    expect(mocks.getDatabase).not.toHaveBeenCalled();
    expect(mocks.getMaskingSetup).toHaveBeenCalledWith({
      workspaceName: "workspaces/default",
      projectName: project,
      databaseName: undefined,
    });
  });

  test("blank filters cannot widen a project-bound chat to a foreign project", async () => {
    const result = JSON.parse(
      await createMaskingOverviewTool({
        context: "projects/sample",
        workspaceName: "workspaces/default",
      })({ project: "projects/other", database: "", semanticTypeId: " " })
    );

    expect(result.error).toMatch(/outside this chat's scope/);
    expect(mocks.getProject).not.toHaveBeenCalled();
    expect(mocks.getMaskingSetup).not.toHaveBeenCalled();
  });

  test.each(["project", "database"] as const)(
    "rejects non-string %s filters rather than treating them as omitted",
    async (field) => {
      const result = JSON.parse(
        await createMaskingOverviewTool({
          context: "projects/sample",
          workspaceName: "workspaces/default",
        })({ [field]: false } as never)
      );

      expect(result.error).toMatch(new RegExp(field));
      expect(mocks.getProject).not.toHaveBeenCalled();
      expect(mocks.getMaskingSetup).not.toHaveBeenCalled();
    }
  );

  test.each(["bound database", "catalog page"])(
    "an explicit project selection ignores the database from the %s",
    async (source) => {
      const project = "projects/sample";
      const database = "instances/primary/databases/app";
      const result = JSON.parse(
        await createMaskingOverviewTool({
          context: project,
          workspaceName: "workspaces/default",
          ...(source === "bound database"
            ? { databaseName: database }
            : {
                page: {
                  kind: "database-catalog" as const,
                  project,
                  names: [database],
                },
              }),
        })({ project })
      );

      expect(result.project).toBe(project);
      expect(result.catalog).toEqual({ status: "not-applicable" });
      expect(mocks.getDatabase).not.toHaveBeenCalled();
      expect(mocks.getDatabaseCatalog).not.toHaveBeenCalled();
      expect(mocks.getMaskingSetup).toHaveBeenCalledWith({
        workspaceName: "workspaces/default",
        projectName: project,
        databaseName: undefined,
      });
    }
  );

  test.each([
    [{}, "instances/primary/databases/app"],
    [
      {
        project: "projects/sample",
        database: "instances/secondary/databases/app",
      },
      "instances/secondary/databases/app",
    ],
  ])(
    "preserves default and explicit database selection for %j",
    async (args, database) => {
      const project = "projects/sample";
      const observed = create(DatabaseSchema$, { name: database, project });
      mocks.getDatabase.mockResolvedValue(observed);
      mocks.getDatabaseCatalog.mockResolvedValue(
        create(DatabaseCatalogSchema, { schemas: [] })
      );
      const result = JSON.parse(
        await createMaskingOverviewTool({
          context: project,
          workspaceName: "workspaces/default",
          databaseName: "instances/primary/databases/app",
        })(args)
      );

      expect(result.catalog).toMatchObject({ status: "available", database });
      expect(mocks.getMaskingSetup).toHaveBeenCalledWith({
        workspaceName: "workspaces/default",
        projectName: project,
        databaseName: database,
        database: observed,
      });
    }
  );

  test("passes fresh instance activation evidence to catalog setup", async () => {
    const project = "projects/sample";
    const database = "instances/primary/databases/app";
    const observed = create(DatabaseSchema$, {
      name: database,
      project,
      instanceResource: create(InstanceResourceSchema, {
        name: "instances/primary",
        activation: false,
      }),
    });
    mocks.getDatabase.mockResolvedValue(observed);
    mocks.getDatabaseCatalog.mockResolvedValue(
      create(DatabaseCatalogSchema, { schemas: [] })
    );

    const result = JSON.parse(
      await createMaskingOverviewTool({
        context: project,
        workspaceName: "workspaces/default",
      })({ database })
    );

    expect(result.catalog).toMatchObject({ status: "available", database });
    expect(mocks.getMaskingSetup).toHaveBeenCalledWith(
      expect.objectContaining({ database: observed, databaseName: database })
    );
  });

  test.each(["read failure", "changed project"])(
    "does not pass stale catalog scope after database %s",
    async (failure) => {
      const database = "instances/primary/databases/app";
      if (failure === "read failure") {
        mocks.getDatabase.mockRejectedValue(new Error("unavailable"));
      } else {
        mocks.getDatabase.mockResolvedValue(
          create(DatabaseSchema$, {
            name: database,
            project: "projects/other",
          })
        );
      }

      const result = JSON.parse(
        await createMaskingOverviewTool({
          context: "projects/sample",
          workspaceName: "workspaces/default",
          databaseName: database,
        })()
      );

      expect(result.catalog).toEqual({ status: "unavailable" });
      expect(mocks.getDatabaseCatalog).not.toHaveBeenCalled();
      expect(mocks.getMaskingSetup).toHaveBeenCalledWith(
        expect.objectContaining({ databaseName: undefined })
      );
      expect(mocks.getMaskingSetup.mock.calls[0][0].database).toBeUndefined();
    }
  );

  test("does not substitute a captured page's project for workspace chat scope", async () => {
    const result = JSON.parse(
      await createMaskingOverviewTool({
        context: "workspaces/default",
        page: { kind: "masking-exemption", project: "projects/different" },
      })()
    );
    expect(result.project).toBeUndefined();
    expect(result.page).toBe("workspace");
    expect(mocks.getProject).not.toHaveBeenCalled();
    expect(mocks.getMaskingSetup).toHaveBeenCalledWith(
      expect.objectContaining({ projectName: undefined })
    );
  });

  test("requires accessible exact project evidence for a workspace selection", async () => {
    mocks.getProject.mockResolvedValue({
      name: "projects/different",
      state: State.ACTIVE,
    });
    const result = JSON.parse(
      await createMaskingOverviewTool({
        context: "workspaces/default",
      })({ project: "projects/sample" })
    );

    expect(result.error).toContain("project");
    expect(mocks.getPolicy).not.toHaveBeenCalled();
    expect(mocks.getMaskingSetup).not.toHaveBeenCalled();
  });

  test("does not inspect a project outside the chat scope", async () => {
    const result = JSON.parse(
      await createMaskingOverviewTool({
        context: "projects/sample",
        workspaceName: "workspaces/default",
      })({ project: "projects/different" })
    );

    expect(result.error).toContain("scope");
    expect(mocks.getProject).not.toHaveBeenCalled();
    expect(mocks.getPolicy).not.toHaveBeenCalled();
  });

  test("reports known read blockers without calling settings APIs or offering inaccessible links", async () => {
    const readAccess = {
      status: "denied",
      scope: "workspaces/default",
      requiredPermissions: ["bb.settings.get"],
      missingPermissions: ["bb.settings.get"],
    };
    const setup = {
      steps: [{ id: "catalog-tags", readAccess }],
    };
    mocks.getMaskingSetup.mockResolvedValue(setup);
    mocks.getSetting.mockResolvedValue(catalogTags());
    const result = JSON.parse(
      await createMaskingOverviewTool({
        context: "workspaces/default",
      })()
    );

    expect(result.setup).toEqual(setup);
    expect(result.catalogTags).toMatchObject({
      status: "unavailable",
      reason: "permission-denied",
      missingPermissions: ["bb.settings.get"],
    });
    expect(result).not.toHaveProperty("classification");
    expect(result).not.toHaveProperty("semanticTypes");
    expect(result.openTargets).not.toContainEqual({
      kind: "open-catalog-tags",
    });
    expect(mocks.getSetting).not.toHaveBeenCalled();
  });

  test("does not read a selected catalog belonging to another project", async () => {
    const database = "instances/primary/databases/app";
    mocks.getDatabase.mockResolvedValue({
      name: database,
      project: "projects/different",
    });
    const result = JSON.parse(
      await createMaskingOverviewTool({
        context: "workspaces/default",
      })({ project: "projects/sample", database })
    );

    expect(result.catalog.status).toBe("unavailable");
    expect(result.openTargets).not.toContainEqual(
      expect.objectContaining({ kind: "open-database-catalog" })
    );
    expect(mocks.getDatabaseCatalog).not.toHaveBeenCalled();
    expect(mocks.getMaskingSetup).toHaveBeenCalledWith(
      expect.objectContaining({ databaseName: undefined })
    );
  });

  test("guides first-time setup when no masking policy exists and read access is confirmed", async () => {
    mocks.getPolicy.mockRejectedValue(
      new ConnectError("missing", Code.NotFound)
    );
    mocks.getMaskingSetup.mockResolvedValue({
      steps: [
        {
          id: "global-masking",
          readAccess: {
            status: "allowed",
            scope: "workspaces/default",
            requiredPermissions: ["bb.policies.getMaskingRulePolicy"],
            missingPermissions: [],
          },
        },
      ],
    });

    const result = JSON.parse(
      await createMaskingOverviewTool({ context: "workspaces/default" })()
    );

    expect(result.maskingPolicy).toMatchObject({
      status: "available",
      configured: false,
      rules: [],
    });
    expect(result.openTargets).toContainEqual({ kind: "open-global-masking" });
  });

  test("blocks initial policy setup on a missing create permission without blocking existing-policy updates", async () => {
    mocks.getPolicy.mockRejectedValue(
      new ConnectError("missing", Code.NotFound)
    );
    mocks.getMaskingSetup.mockResolvedValue({
      steps: [
        {
          id: "global-masking",
          readAccess: { status: "allowed" },
          configure: {
            status: "allowed",
            scope: "workspaces/default",
            requiredPermissions: ["bb.policies.updateMaskingRulePolicy"],
            missingPermissions: [],
          },
          additionalRequirements: [
            {
              source: "backend",
              condition: "when-policy-missing",
              permission: "bb.policies.createMaskingRulePolicy",
              status: "denied",
              scope: "workspaces/default",
              requiredPermissions: ["bb.policies.createMaskingRulePolicy"],
              missingPermissions: ["bb.policies.createMaskingRulePolicy"],
            },
          ],
        },
      ],
    });
    const result = JSON.parse(
      await createMaskingOverviewTool({ context: "workspaces/default" })()
    );
    expect(result.setup.steps[0].configure).toMatchObject({
      status: "denied",
      missingPermissions: ["bb.policies.createMaskingRulePolicy"],
    });
    expect(result.setup.steps[0].configure.requiredPermissions).toEqual(
      expect.arrayContaining([
        "bb.policies.createMaskingRulePolicy",
        "bb.policies.updateMaskingRulePolicy",
      ])
    );
  });

  test("does not turn an absent policy into a settings link without confirmed read access", async () => {
    mocks.getPolicy.mockRejectedValue(
      new ConnectError("missing", Code.NotFound)
    );
    const result = JSON.parse(
      await createMaskingOverviewTool({ context: "workspaces/default" })()
    );
    expect(result.openTargets).not.toContainEqual({
      kind: "open-global-masking",
    });
    expect(result.maskingPolicy).toMatchObject({
      status: "unavailable",
      reason: "permission-unverified",
    });
  });

  test("does not offer a settings-page link when route read eligibility is unknown", async () => {
    mocks.getSetting.mockResolvedValue(catalogTags());
    const result = JSON.parse(
      await createMaskingOverviewTool({ context: "workspaces/default" })()
    );
    expect(result.catalogTags.status).toBe("available");
    expect(result.openTargets).not.toContainEqual({
      kind: "open-catalog-tags",
    });
  });

  test("reports server-provided built-in types, levels, and custom tags with confirmed read access", async () => {
    mocks.getSetting.mockResolvedValue(
      catalogTags({
        customTags: [
          {
            key: "classification",
            title: "Classification",
            allowedValues: ["Contact", "Health"],
          },
        ],
      })
    );
    mocks.getMaskingSetup.mockResolvedValue({
      steps: [{ id: "catalog-tags", readAccess: { status: "allowed" } }],
    });

    const result = JSON.parse(
      await createMaskingOverviewTool({ context: "workspaces/default" })()
    );

    expect(result.catalogTags).toEqual({
      status: "available",
      semanticTypes: [
        { id: "bb.email", title: "Email", description: "", builtIn: true },
        { id: "bb.phone", title: "Phone", description: "", builtIn: true },
      ],
      totalSemanticTypes: 2,
      semanticTypesTruncated: false,
      levels: [
        { level: 1, title: "Level 1" },
        { level: 2, title: "Level 2" },
      ],
      totalLevels: 2,
      customTags: [
        {
          key: "classification",
          title: "Classification",
          allowedValues: ["Contact", "Health"],
          totalAllowedValues: 2,
        },
      ],
      totalCustomTags: 1,
    });
    expect(result.openTargets).toContainEqual({ kind: "open-catalog-tags" });
  });

  test.each([Code.NotFound, Code.PermissionDenied, Code.Unavailable])(
    "does not invent catalog tags after a failed setting read with code %s",
    async (code) => {
      mocks.getSetting.mockRejectedValue(new ConnectError("read failed", code));
      mocks.getMaskingSetup.mockResolvedValue({
        steps: [{ id: "catalog-tags", readAccess: { status: "allowed" } }],
      });

      const result = JSON.parse(
        await createMaskingOverviewTool({ context: "workspaces/default" })()
      );

      expect(result.catalogTags).toEqual({ status: "unavailable" });
      expect(result.openTargets).not.toContainEqual({
        kind: "open-catalog-tags",
      });
    }
  );

  test("returns policy and catalog metadata without exposing exemption identities, salts, or row values", async () => {
    mocks.getMaskingSetup.mockResolvedValue({
      steps: [
        "global-masking",
        "catalog-tags",
        "database-catalog",
        "masking-exemptions",
      ].map((id) => ({ id, readAccess: { status: "allowed" } })),
    });
    const project = "projects/sample";
    const database = `${project}/instances/primary/databases/app`;
    const page: AgentPageResource = {
      kind: "database-catalog",
      project,
      names: [database],
    };
    mocks.getPolicy.mockImplementation(async ({ name }: { name: string }) => {
      if (name.endsWith("MASKING_RULE")) {
        return {
          enforce: true,
          inheritFromParent: false,
          policy: {
            case: "maskingRulePolicy",
            value: {
              rules: [
                {
                  id: "rule-email",
                  condition: {
                    expression: 'resource.tags.bb.semantic_type == "bb.email"',
                  },
                  algorithm: {
                    mask: {
                      case: "sha256Mask",
                      value: { salt: "never expose this salt" },
                    },
                  },
                },
                {
                  id: "rule-phone",
                  condition: { expression: 'resource.column_name == "phone"' },
                  algorithm: {
                    mask: {
                      case: "innerOuterMask",
                      value: {
                        type: MaskingAlgorithm_InnerOuterMask_MaskType.INNER,
                        prefixLen: 1,
                        suffixLen: 2,
                        substitution: "*",
                      },
                    },
                  },
                },
              ],
            },
          },
        };
      }
      return {
        policy: {
          case: "maskingExemptionPolicy",
          value: {
            exemptions: [
              {
                members: ["user:private@example.com"],
                condition: { expression: 'resource.column_name == "email"' },
              },
            ],
          },
        },
      };
    });
    mocks.getSetting.mockResolvedValue(catalogTags());
    mocks.getDatabase.mockResolvedValue({ name: database, project });
    mocks.getDatabaseCatalog.mockResolvedValue(
      create(DatabaseCatalogSchema, {
        name: `${database}/catalog`,
        tags: { "bb.level": { value: { case: "intValue", value: 1 } } },
        schemas: [
          {
            name: "app",
            tags: {},
            tables: [
              {
                name: "users",
                tags: {
                  "bb.level": { value: { case: "intValue", value: 2 } },
                  classification: {
                    value: { case: "stringValue", value: "Contact" },
                  },
                },
                kind: {
                  case: "columns",
                  value: {
                    columns: [
                      {
                        name: "email",
                        tags: {
                          "bb.semantic_type": {
                            value: { case: "stringValue", value: "bb.email" },
                          },
                          "bb.level": {
                            value: { case: "intValue", value: 1 },
                          },
                        },
                      },
                    ],
                  },
                },
              },
            ],
          },
        ],
      })
    );

    const result = await createMaskingOverviewTool({
      page,
      workspaceName: "workspaces/default",
    })();
    const overview = JSON.parse(result);

    expect(overview.maskingPolicy.rules).toEqual([
      {
        id: "rule-email",
        condition: 'resource.tags.bb.semantic_type == "bb.email"',
        algorithm: { kind: "sha256-mask", saltConfigured: true },
      },
      {
        id: "rule-phone",
        condition: 'resource.column_name == "phone"',
        algorithm: {
          kind: "inner-outer-mask",
          type: "inner",
          prefixLen: 1,
          suffixLen: 2,
          substitution: "*",
        },
      },
    ]);
    expect(overview.catalog).toMatchObject({
      status: "available",
      database,
      databaseTags: { "bb.level": 1 },
      containers: [
        {
          schema: "app",
          table: "users",
          tags: { "bb.level": 2, classification: "Contact" },
        },
      ],
      columns: [
        {
          schema: "app",
          table: "users",
          column: "email",
          tags: { "bb.semantic_type": "bb.email", "bb.level": 1 },
          effectiveLevel: 2,
        },
      ],
      totalColumns: 1,
      truncated: false,
    });
    expect(overview.catalogTags.semanticTypes).toContainEqual(
      expect.objectContaining({ id: "bb.email", builtIn: true })
    );
    expect(overview).not.toHaveProperty("classification");
    expect(overview.exemptions.exemptions).toEqual([
      {
        memberCount: 1,
        condition: 'resource.column_name == "email"',
      },
    ]);
    expect(overview.openTargets).toEqual(
      expect.arrayContaining([
        { kind: "open-global-masking" },
        { kind: "open-catalog-tags" },
        { kind: "open-project-masking-exemptions", project },
        { kind: "open-database-catalog", project, database },
      ])
    );
    expect(result).not.toContain("private@example.com");
    expect(result).not.toContain("never expose this salt");
    expect(result).not.toContain("actual-row-value");
    expect(
      mocks.getDatabase.mock.calls[0][1].contextValues.get(silentContextKey)
    ).toBe(true);
    expect(
      mocks.getDatabaseCatalog.mock.calls[0][1].contextValues.get(
        silentContextKey
      )
    ).toBe(true);
    expect(mocks.getDatabaseCatalog).toHaveBeenCalledWith(
      create(GetDatabaseCatalogRequestSchema, {
        name: `${database}/catalog`,
      }),
      expect.objectContaining({ contextValues: expect.anything() })
    );
  });

  test.each<[string, unknown, unknown]>([
    [
      "full mask with the server default",
      { case: "fullMask", value: { substitution: "" } },
      { kind: "full-mask", substitution: "******" },
    ],
    [
      "full mask with a substitution",
      { case: "fullMask", value: { substitution: "#" } },
      { kind: "full-mask", substitution: "#" },
    ],
    [
      "built-in partial mask",
      { case: "defaultPartialMask", value: {} },
      {
        kind: "default-partial-mask",
        stringAndBytes: {
          visiblePortion: "length-dependent middle portion",
          prefix: "**",
          suffix: "**",
        },
      },
    ],
    ["reveal", { case: "reveal", value: {} }, { kind: "reveal" }],
    [
      "sha256 without a salt",
      { case: "sha256Mask", value: { salt: "" } },
      { kind: "sha256-mask", saltConfigured: false },
    ],
    ["a missing algorithm", undefined, { kind: "unspecified" }],
  ])("summarizes a rule with %s", async (_, mask, algorithm) => {
    mocks.getPolicy.mockResolvedValue({
      enforce: true,
      policy: {
        case: "maskingRulePolicy",
        value: {
          rules: [
            {
              id: "rule-1",
              condition: { expression: "true" },
              ...(mask ? { algorithm: { mask } } : {}),
            },
          ],
        },
      },
    });

    const result = JSON.parse(
      await createMaskingOverviewTool({ context: "workspaces/default" })()
    );

    expect(result.maskingPolicy.rules).toEqual([
      { id: "rule-1", condition: "true", algorithm },
    ]);
  });

  test("bounds range-mask slices in rule summaries", async () => {
    mocks.getPolicy.mockResolvedValue({
      policy: {
        case: "maskingRulePolicy",
        value: {
          rules: [
            {
              id: "rule-1",
              condition: { expression: "true" },
              algorithm: {
                mask: {
                  case: "rangeMask",
                  value: {
                    slices: Array.from({ length: 21 }, (_, index) => ({
                      start: index * 2,
                      end: index * 2 + 1,
                      substitution: "x".repeat(501),
                    })),
                  },
                },
              },
            },
          ],
        },
      },
    });

    const result = JSON.parse(
      await createMaskingOverviewTool({ context: "workspaces/default" })()
    );

    const [rule] = result.maskingPolicy.rules;
    expect(rule.algorithm).toMatchObject({
      kind: "range-mask",
      totalSlices: 21,
      truncated: true,
    });
    expect(rule.algorithm.slices).toHaveLength(20);
    expect(rule.algorithm.slices[0].substitution).toBe(`${"x".repeat(500)}...`);
  });

  test("refuses project exemption context without an exact project page", async () => {
    const page = {
      kind: "masking-exemption",
      project: "projects/sample",
    } as AgentPageResource;
    const result = await createMaskingOverviewTool({ page })();

    expect(JSON.parse(result)).toEqual({
      error: "A workspace context is required to inspect masking settings.",
    });
    expect(mocks.getPolicy).not.toHaveBeenCalled();
    expect(mocks.getSetting).not.toHaveBeenCalled();
  });

  test("bounds semantic types and counts every type before truncation", async () => {
    mocks.getSetting.mockResolvedValue(
      catalogTags({
        semanticTypes: [
          { id: "bb.email", title: "Email" },
          ...Array.from({ length: 101 }, (_, index) => ({
            id: `custom-${index}`,
            title: `Custom ${index}`,
            description: "x".repeat(501),
          })),
        ],
      })
    );

    const result = JSON.parse(
      await createMaskingOverviewTool({
        page: { kind: "catalog-tags" },
        workspaceName: "workspaces/default",
      })()
    );

    expect(result.page).toBe("catalog-tags");
    expect(result.catalogTags.semanticTypes).toHaveLength(100);
    expect(result.catalogTags.totalSemanticTypes).toBe(102);
    expect(result.catalogTags.semanticTypesTruncated).toBe(true);
    expect(result.catalogTags.semanticTypes[0]).toEqual({
      id: "bb.email",
      title: "Email",
      description: "",
      builtIn: true,
    });
    expect(result.catalogTags.semanticTypes[1]).toEqual({
      id: "custom-0",
      title: "Custom 0",
      description: `${"x".repeat(500)}...`,
      builtIn: false,
    });
  });

  test("looks up an exact saved type beyond the bounded catalog without exposing other types", async () => {
    mocks.getSetting.mockResolvedValue(
      catalogTags({
        semanticTypes: Array.from({ length: 150 }, (_, index) => ({
          id: `custom-${index}`,
          title: `Custom ${index}`,
          description: "Configured type",
        })),
      })
    );
    const overview = createMaskingOverviewTool({
      context: "workspaces/default",
    });
    const bounded = JSON.parse(await overview());
    expect(bounded.catalogTags.semanticTypes).toHaveLength(100);
    expect(bounded.catalogTags.semanticTypesTruncated).toBe(true);

    const response = await overview({ semanticTypeId: "custom-149" });
    const result = JSON.parse(response);
    expect(result.catalogTags).toMatchObject({
      status: "available",
      requestedTypeId: "custom-149",
      requestedTypeFound: true,
      semanticTypes: [
        {
          id: "custom-149",
          title: "Custom 149",
          description: "Configured type",
          builtIn: false,
        },
      ],
      totalSemanticTypes: 150,
      semanticTypesTruncated: false,
    });
    expect(response).not.toContain('"custom-148"');
  });

  test("refreshes a newly saved exact type instead of substituting the first available type", async () => {
    const type = { id: "newly-created", title: "Custom type" };
    mocks.getSetting.mockResolvedValue(catalogTags());
    const overview = createMaskingOverviewTool({
      context: "workspaces/default",
    });
    expect(
      JSON.parse(await overview({ semanticTypeId: type.id })).catalogTags
    ).toMatchObject({
      requestedTypeId: type.id,
      requestedTypeFound: false,
      semanticTypes: [],
      semanticTypesTruncated: false,
    });
    mocks.getSetting.mockResolvedValue(
      catalogTags({ semanticTypes: [{ id: "bb.email", title: "Email" }, type] })
    );
    expect(
      JSON.parse(await overview({ semanticTypeId: type.id })).catalogTags
    ).toMatchObject({
      requestedTypeId: type.id,
      requestedTypeFound: true,
      semanticTypes: [{ id: type.id, title: type.title, builtIn: false }],
    });
  });

  test("does not bypass catalog tag read authorization for exact lookup", async () => {
    mocks.getMaskingSetup.mockResolvedValue({
      steps: [
        {
          id: "catalog-tags",
          readAccess: {
            status: "denied",
            scope: "workspaces/default",
            requiredPermissions: ["bb.settings.get"],
            missingPermissions: ["bb.settings.get"],
          },
        },
      ],
    });
    const result = JSON.parse(
      await createMaskingOverviewTool({ context: "workspaces/default" })({
        semanticTypeId: "custom-149",
      })
    );
    expect(result.catalogTags).toMatchObject({
      status: "unavailable",
      reason: "permission-denied",
    });
    expect(mocks.getSetting).not.toHaveBeenCalled();
    expect(result.catalogTags.requestedTypeFound).toBeUndefined();
  });

  test("does not trim a nonblank exact semantic type ID", async () => {
    mocks.getSetting.mockResolvedValue(catalogTags());
    const result = JSON.parse(
      await createMaskingOverviewTool({ context: "workspaces/default" })({
        semanticTypeId: " bb.email ",
      })
    );

    expect(result.catalogTags).toMatchObject({
      status: "available",
      requestedTypeId: " bb.email ",
      requestedTypeFound: false,
      semanticTypes: [],
    });
  });

  test.each([null, 12, "bad\0id", "x".repeat(501), " ".repeat(501)])(
    "rejects invalid exact type ID %j before reading resources",
    async (semanticTypeId) => {
      const result = JSON.parse(
        await createMaskingOverviewTool({ context: "workspaces/default" })({
          semanticTypeId,
        } as never)
      );
      expect(result.error).toMatch(/semantic type/i);
      expect(mocks.getMaskingSetup).not.toHaveBeenCalled();
      expect(mocks.getSetting).not.toHaveBeenCalled();
    }
  );

  test("includes nested document and array fields with their semantic types", async () => {
    const project = "projects/sample";
    const database = `${project}/instances/primary/databases/app`;
    mocks.getDatabase.mockResolvedValue({ name: database, project });
    mocks.getDatabaseCatalog.mockResolvedValue(
      create(DatabaseCatalogSchema, {
        name: `${database}/catalog`,
        schemas: [
          {
            name: "app",
            tables: [
              {
                name: "users",
                kind: {
                  case: "objectSchema",
                  value: {
                    type: ObjectSchema_Type.OBJECT,
                    kind: {
                      case: "structKind",
                      value: {
                        properties: {
                          contact: {
                            type: ObjectSchema_Type.OBJECT,
                            kind: {
                              case: "structKind",
                              value: {
                                properties: {
                                  email: {
                                    type: ObjectSchema_Type.STRING,
                                    semanticType: "email-id",
                                  },
                                },
                              },
                            },
                          },
                          phones: {
                            type: ObjectSchema_Type.ARRAY,
                            kind: {
                              case: "arrayKind",
                              value: {
                                kind: {
                                  type: ObjectSchema_Type.OBJECT,
                                  kind: {
                                    case: "structKind",
                                    value: {
                                      properties: {
                                        number: {
                                          type: ObjectSchema_Type.STRING,
                                          semanticType: "phone-id",
                                        },
                                      },
                                    },
                                  },
                                },
                              },
                            },
                          },
                          tags: {
                            type: ObjectSchema_Type.ARRAY,
                            kind: {
                              case: "arrayKind",
                              value: {
                                kind: { type: ObjectSchema_Type.STRING },
                              },
                            },
                          },
                        },
                      },
                    },
                  },
                },
              },
            ],
          },
        ],
      })
    );

    const result = JSON.parse(
      await createMaskingOverviewTool({
        page: { kind: "database-catalog", project, names: [database] },
        workspaceName: "workspaces/default",
      })()
    );

    expect(result.catalog).toEqual({
      status: "available",
      database,
      databaseTags: {},
      containers: [],
      columns: [
        {
          schema: "app",
          table: "users",
          column: "contact.email",
          tags: { "bb.semantic_type": "email-id" },
          effectiveLevel: 0,
        },
        {
          schema: "app",
          table: "users",
          column: "phones.number",
          tags: { "bb.semantic_type": "phone-id" },
          effectiveLevel: 0,
        },
        {
          schema: "app",
          table: "users",
          column: "tags",
          tags: {},
          effectiveLevel: 0,
        },
      ],
      totalColumns: 3,
      truncated: false,
    });
  });

  test("bounds combined relational columns and document fields without losing the total count", async () => {
    const project = "projects/sample";
    const database = `${project}/instances/primary/databases/app`;
    mocks.getDatabase.mockResolvedValue({ name: database, project });
    mocks.getDatabaseCatalog.mockResolvedValue(
      create(DatabaseCatalogSchema, {
        name: `${database}/catalog`,
        schemas: [
          {
            name: "app",
            tables: [
              {
                name: "users",
                kind: {
                  case: "columns",
                  value: { columns: [{ name: "email" }] },
                },
              },
              {
                name: "documents",
                kind: {
                  case: "objectSchema",
                  value: {
                    type: ObjectSchema_Type.OBJECT,
                    kind: {
                      case: "structKind",
                      value: {
                        properties: Object.fromEntries(
                          Array.from({ length: 200 }, (_, index) => [
                            `field_${index}`,
                            create(ObjectSchemaSchema, {
                              type: ObjectSchema_Type.STRING,
                              semanticType: "email-id",
                            }),
                          ])
                        ),
                      },
                    },
                  },
                },
              },
            ],
          },
        ],
      })
    );

    const result = JSON.parse(
      await createMaskingOverviewTool({
        page: { kind: "database-catalog", project, names: [database] },
        workspaceName: "workspaces/default",
      })()
    );

    expect(result.catalog.columns).toHaveLength(200);
    expect(result.catalog.totalColumns).toBe(201);
    expect(result.catalog.truncated).toBe(true);
    expect(result.catalog.columns[199]).toEqual({
      schema: "app",
      table: "documents",
      column: "field_198",
      tags: { "bb.semantic_type": "email-id" },
      effectiveLevel: 0,
    });
  });

  test("reports a column's effective level as the highest level across its containers", async () => {
    const project = "projects/sample";
    const database = `${project}/instances/primary/databases/app`;
    const level = (value: number) => ({
      "bb.level": { value: { case: "intValue" as const, value } },
    });
    mocks.getDatabase.mockResolvedValue({ name: database, project });
    mocks.getDatabaseCatalog.mockResolvedValue(
      create(DatabaseCatalogSchema, {
        name: `${database}/catalog`,
        tags: level(1),
        schemas: [
          {
            name: "app",
            tags: level(3),
            tables: [
              {
                name: "users",
                kind: {
                  case: "columns",
                  value: {
                    columns: [{ name: "id" }, { name: "ssn", tags: level(4) }],
                  },
                },
              },
            ],
          },
        ],
      })
    );

    const result = JSON.parse(
      await createMaskingOverviewTool({
        page: { kind: "database-catalog", project, names: [database] },
        workspaceName: "workspaces/default",
      })()
    );

    expect(result.catalog.databaseTags).toEqual({ "bb.level": 1 });
    expect(result.catalog.containers).toEqual([
      { schema: "app", tags: { "bb.level": 3 } },
    ]);
    expect(
      result.catalog.columns.map(
        ({
          column,
          effectiveLevel,
        }: {
          column: string;
          effectiveLevel: number;
        }) => [column, effectiveLevel]
      )
    ).toEqual([
      ["id", 3],
      ["ssn", 4],
    ]);
  });

  test("verifies a catalog database belongs to the page project before reading its catalog", async () => {
    const page: AgentPageResource = {
      kind: "database-catalog",
      project: "projects/sample",
      names: ["projects/sample/instances/primary/databases/app"],
    };
    mocks.getPolicy.mockRejectedValue(new Error("unavailable"));
    mocks.getSetting.mockRejectedValue(new Error("unavailable"));
    mocks.getDatabase.mockResolvedValue({
      name: "projects/other/instances/primary/databases/app",
      project: "projects/other",
    });

    const result = JSON.parse(
      await createMaskingOverviewTool({
        page,
        workspaceName: "workspaces/default",
      })()
    );

    expect(result.catalog.status).toBe("unavailable");
    expect(mocks.getDatabaseCatalog).not.toHaveBeenCalled();
    expect(mocks.getDatabase).toHaveBeenCalledWith(
      create(GetDatabaseRequestSchema, {
        name: "projects/sample/instances/primary/databases/app",
      }),
      expect.objectContaining({ contextValues: expect.anything() })
    );
  });
});
