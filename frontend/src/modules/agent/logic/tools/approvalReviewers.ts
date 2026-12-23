import { create } from "@bufbuild/protobuf";
import { createContextValues } from "@connectrpc/connect";
import {
  groupServiceClientConnect,
  projectServiceClientConnect,
  serviceAccountServiceClientConnect,
  userServiceClientConnect,
  workloadIdentityServiceClientConnect,
  workspaceServiceClientConnect,
} from "@/api";
import { silentContextKey } from "@/api/context-key";
import { ensureGroupIdentifier } from "@/stores/app/group";
import { State } from "@/types/proto-es/v1/common_pb";
import { GetGroupRequestSchema } from "@/types/proto-es/v1/group_service_pb";
import {
  type Binding,
  GetIamPolicyRequestSchema,
  type IamPolicy,
} from "@/types/proto-es/v1/iam_policy_pb";
import { GetServiceAccountRequestSchema } from "@/types/proto-es/v1/service_account_service_pb";
import { GetUserRequestSchema } from "@/types/proto-es/v1/user_service_pb";
import { GetWorkloadIdentityRequestSchema } from "@/types/proto-es/v1/workload_identity_service_pb";
import { AccountType, getAccountTypeByEmail } from "@/types/v1/user";
import { convertMemberToFullname } from "@/utils/v1/iam";

const MAX_BINDINGS = 50;
const MAX_GROUPS = 10;
const MAX_PRINCIPALS = 20;
const MAX_UNRESOLVED = 30;
const MAX_MEMBERS = 200;
const EXPIRATION_CONDITION =
  /^\s*request\.time\s*<\s*timestamp\(\s*"([^"]+)"\s*\)\s*$/;

type PolicySource = "project" | "workspace";
type PrincipalKind = "user" | "serviceAccount" | "workloadIdentity";
type Candidate = {
  name: string;
  kind: PrincipalKind;
  sources: Set<PolicySource>;
  viaGroups: Set<string>;
};
type Unresolved = {
  kind: PrincipalKind | "group" | "binding";
  name?: string;
  source?: PolicySource;
  reason: string;
};

function isExactScope(
  value: string | undefined,
  prefix: string
): value is string {
  return (
    typeof value === "string" &&
    value.length <= 200 &&
    new RegExp(`^${prefix}/(?!-$)[A-Za-z0-9_-]+$`).test(value)
  );
}

function bindingState(binding: Binding, now: number) {
  const expression = binding.condition?.expression ?? "";
  if (!expression.trim()) return "active";
  const canonical = expression.match(EXPIRATION_CONDITION);
  if (!canonical) return "unresolved";
  // Only prove timestamp semantics for the canonical UTC form emitted by the UI.
  const utc = canonical[1].match(
    /^(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2})(?:\.(\d{1,3}))?Z$/
  );
  if (!utc) return "unresolved";
  const normalized = `${utc[1]}.${(utc[2] ?? "").padEnd(3, "0")}Z`;
  const deadline = new Date(normalized).getTime();
  if (
    !Number.isFinite(deadline) ||
    new Date(deadline).toISOString() !== normalized
  )
    return "unresolved";
  return deadline > now ? "active" : "expired";
}

function principalKind(name: string): PrincipalKind | undefined {
  if (/^users\/[^/\s:]+$/.test(name)) return "user";
  if (/^serviceAccounts\/[^/\s:]+$/.test(name)) return "serviceAccount";
  if (/^workloadIdentities\/[^/\s:]+$/.test(name)) return "workloadIdentity";
  return undefined;
}

export function createApprovalReviewersTool(options: {
  projectName?: string;
  workspaceName?: string;
  isCurrent?: () => boolean;
}) {
  const isCurrent = options.isCurrent ?? (() => true);
  const staleResult = () =>
    JSON.stringify({
      error: "This chat's execution scope is no longer current.",
    });

  return async (args: { role?: unknown }): Promise<string> => {
    if (!isExactScope(options.projectName, "projects")) {
      return JSON.stringify({
        error: "Select an exact Project in this chat first.",
      });
    }
    if (
      !args ||
      typeof args !== "object" ||
      Array.isArray(args) ||
      Object.keys(args).some((key) => key !== "role") ||
      typeof args.role !== "string" ||
      args.role.length > 200 ||
      !/^roles\/[A-Za-z0-9_.-]+$/.test(args.role)
    ) {
      return JSON.stringify({
        error:
          "Provide one exact roles/{role} name; Project and Workspace come from this chat.",
      });
    }
    if (!isCurrent()) return staleResult();

    const project = options.projectName;
    const workspace = isExactScope(options.workspaceName, "workspaces")
      ? options.workspaceName
      : undefined;
    const role = args.role;
    const observedAt = new Date().toISOString();
    const callOptions = {
      contextValues: createContextValues().set(silentContextKey, true),
    };
    const policyResults = await Promise.allSettled([
      projectServiceClientConnect.getIamPolicy(
        create(GetIamPolicyRequestSchema, { resource: project }),
        callOptions
      ),
      workspace && isCurrent()
        ? workspaceServiceClientConnect.getIamPolicy(
            create(GetIamPolicyRequestSchema, { resource: workspace }),
            callOptions
          )
        : Promise.resolve(undefined),
    ]);
    if (!isCurrent()) return staleResult();

    const policies: { source: PolicySource; policy: IamPolicy }[] = [];
    const sources = {
      projectPolicy: "unavailable",
      workspacePolicy: "unavailable",
    };
    for (const [index, result] of policyResults.entries()) {
      if (result.status !== "fulfilled" || !result.value) continue;
      if (index === 0) sources.projectPolicy = "available";
      else sources.workspacePolicy = "available";
      policies.push({
        source: index === 0 ? "project" : "workspace",
        policy: result.value,
      });
    }

    let truncated = false;
    const unresolved: Unresolved[] = [];
    const candidates = new Map<string, Candidate>();
    const groups = new Map<string, Set<PolicySource>>();
    const allUsersSources = new Set<PolicySource>();
    const addUnresolved = (fact: Unresolved) => {
      if (unresolved.length < MAX_UNRESOLVED) unresolved.push(fact);
      else truncated = true;
    };
    const addCandidate = (
      member: string,
      source: PolicySource,
      group?: string
    ) => {
      if (
        member.length > 512 ||
        !/^(user:|users\/|serviceAccount:|serviceAccounts\/|workloadIdentity:|workloadIdentities\/)/.test(
          member
        )
      ) {
        addUnresolved({
          kind: "binding",
          source,
          reason: "unsupported_member",
        });
        return;
      }
      const name = principalKind(member)
        ? member
        : convertMemberToFullname(member);
      const kind = principalKind(name);
      if (!kind) {
        addUnresolved({
          kind: "binding",
          source,
          reason: "unsupported_member",
        });
        return;
      }
      const email = name.slice(name.indexOf("/") + 1);
      // A machine bound as a human does not match the server's typed member.
      if (
        kind === "user" &&
        getAccountTypeByEmail(email) !== AccountType.USER
      ) {
        return;
      }
      let candidate = candidates.get(name);
      if (!candidate) {
        if (candidates.size >= MAX_PRINCIPALS) {
          truncated = true;
          return;
        }
        candidate = {
          name,
          kind,
          sources: new Set(),
          viaGroups: new Set(),
        };
        candidates.set(name, candidate);
      }
      candidate.sources.add(source);
      if (group) candidate.viaGroups.add(group);
    };

    let bindingCount = 0;
    let memberCount = 0;
    for (const { source, policy } of policies) {
      for (const binding of policy.bindings) {
        if (binding.role !== role) continue;
        bindingCount += 1;
        if (bindingCount > MAX_BINDINGS) {
          truncated = true;
          break;
        }
        const state = bindingState(binding, Date.now());
        if (state === "expired") continue;
        if (state === "unresolved") {
          addUnresolved({
            kind: "binding",
            source,
            reason: "condition_not_evaluated",
          });
          continue;
        }
        for (const member of binding.members) {
          memberCount += 1;
          if (memberCount > MAX_MEMBERS) {
            truncated = true;
            break;
          }
          if (member === "allUsers") {
            allUsersSources.add(source);
          } else if (
            member.length <= 512 &&
            /^(group:|groups\/)[^/\s:]+$/.test(member)
          ) {
            const name = ensureGroupIdentifier(member);
            let groupSources = groups.get(name);
            if (!groupSources) {
              if (groups.size >= MAX_GROUPS) {
                truncated = true;
                continue;
              }
              groupSources = new Set();
              groups.set(name, groupSources);
            }
            groupSources.add(source);
          } else {
            addCandidate(member, source);
          }
        }
      }
    }

    if (!isCurrent()) return staleResult();
    const groupEntries = [...groups.entries()];
    const groupResults = await Promise.allSettled(
      groupEntries.map(([name]) =>
        isCurrent()
          ? groupServiceClientConnect.getGroup(
              create(GetGroupRequestSchema, { name }),
              callOptions
            )
          : Promise.reject(new Error("Stale execution scope"))
      )
    );
    if (!isCurrent()) return staleResult();
    for (const [index, result] of groupResults.entries()) {
      const [name, groupSources] = groupEntries[index];
      if (result.status === "rejected") {
        addUnresolved({ kind: "group", name, reason: "unavailable" });
        continue;
      }
      const group = result.value;
      // GetGroup resolves IDs but returns the email-preferred canonical name.
      const canonicalName = group.email ? `groups/${group.email}` : name;
      if (
        group.name !== canonicalName ||
        (name.includes("@") && group.name !== name)
      ) {
        addUnresolved({ kind: "group", name, reason: "identity_mismatch" });
        continue;
      }
      for (const member of group.members.slice(0, MAX_MEMBERS)) {
        if (!/^users\/[^/\s:]+$/.test(member.member)) {
          addUnresolved({ kind: "group", name, reason: "unsupported_member" });
          continue;
        }
        for (const source of groupSources)
          addCandidate(member.member, source, name);
      }
      if (group.members.length > MAX_MEMBERS) truncated = true;
    }

    if (!isCurrent()) return staleResult();
    const candidateEntries = [...candidates.values()];
    const principalResults = await Promise.allSettled(
      candidateEntries.map(({ name, kind }) => {
        if (!isCurrent())
          return Promise.reject(new Error("Stale execution scope"));
        if (kind === "serviceAccount") {
          return serviceAccountServiceClientConnect.getServiceAccount(
            create(GetServiceAccountRequestSchema, { name }),
            callOptions
          );
        }
        if (kind === "workloadIdentity") {
          return workloadIdentityServiceClientConnect.getWorkloadIdentity(
            create(GetWorkloadIdentityRequestSchema, { name }),
            callOptions
          );
        }
        return userServiceClientConnect.getUser(
          create(GetUserRequestSchema, { name }),
          callOptions
        );
      })
    );
    if (!isCurrent()) return staleResult();
    const holders = principalResults.flatMap((result, index) => {
      const candidate = candidateEntries[index];
      const { name, kind } = candidate;
      if (result.status === "rejected") {
        addUnresolved({ kind, name, reason: "unavailable" });
        return [];
      }
      const principal = result.value;
      if (
        principal.name !== name ||
        principal.email !== name.slice(name.indexOf("/") + 1)
      ) {
        addUnresolved({ kind, name, reason: "identity_mismatch" });
        return [];
      }
      if (principal.state === State.DELETED) return [];
      if (principal.state !== State.ACTIVE) {
        addUnresolved({ kind, name, reason: "state_unavailable" });
        return [];
      }
      return [
        {
          name,
          kind,
          title: principal.title.slice(0, 200),
          sources: [...candidate.sources].sort((left, right) =>
            left.localeCompare(right)
          ),
          viaGroups: [...candidate.viaGroups].sort((left, right) =>
            left.localeCompare(right)
          ),
        },
      ];
    });

    return JSON.stringify({
      project,
      workspace,
      role,
      observedAt,
      membershipOnly: true,
      requestEligibility: "not_evaluated",
      coverage: "active_resolved_principals_only",
      status:
        policies.length === 0
          ? "unavailable"
          : policies.length < 2 || truncated || unresolved.length > 0
            ? "partial"
            : "available",
      sources,
      holders: holders.sort((left, right) =>
        left.name.localeCompare(right.name)
      ),
      allUsers: [...allUsersSources]
        .sort((left, right) => left.localeCompare(right))
        .map((source) => ({ source })),
      unresolved,
      truncated,
    });
  };
}
