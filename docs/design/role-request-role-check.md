# Role requests: check the requested role on the server

Status: implemented in this PR · 2026-12-23 · BYT-10777

A role request is a `ROLE_GRANT` issue. It asks Bytebase to give a user a role in one project, and
the role is added to the project's members when the request is approved. The console's form offers
only the roles that make sense in a project, but the server does not check which role a request
names. The rule this doc lands on: **a role request names a role that exists and is not a workspace
role, and the server refuses any other when the request is filed.**

## Problem

A project gets a new member role in two ways, and the check on the role lives in only one of them.

| Way | Is the role checked on the server? |
|---|---|
| `ProjectService/SetIamPolicy` | Yes: every role that gains a member must exist |
| `IssueService/CreateIssue` with a role request | No: only that a role is given |

So a typo in an API request goes unnoticed until someone finds a member with a role that does
nothing, and a request can name a role that is not meant for a single project.

## Principle

> A role request can name the roles the console's form offers: a predefined project role or a custom
> role.

## Decisions

**D1 · The role must exist.** It is a predefined role or a custom role of the caller's workspace. A
custom role of another workspace does not exist here.

**D2 · The role must not be a workspace role.** The workspace roles are Workspace admin, Workspace
DBA and Workspace member. The console already leaves out the same three
(`PRESET_WORKSPACE_ROLES` in `frontend/src/types/iam/role.ts`). Custom roles stay allowed, because a
custom role has no scope of its own and the console offers it. An existence check alone, as
`SetIamPolicy` has, is not enough: workspace roles exist.

**D3 · The check runs when the request is filed, not when the role is granted.** The requester is
there to read the error and correct the request. A refusal after approval would leave an approved
request that never completes.

**D4 · A request may name another user, as today.** A service account that files requests for users is
a real use, and the issue page shows the approver both who receives the role and who asked for it.
Requiring `bb.projects.setIamPolicy` to file for someone else was rejected: it is far more power
than filing a request.

## What the server answers

The table covers a request that would be accepted today, apart from its role. The existing checks
(permission, plan, title, receiver, condition) are unchanged and still answer as they do now.

| Role in the request | Answer |
|---|---|
| A predefined project role, such as `roles/projectDeveloper` | Filed, as today |
| A custom role of the workspace | Filed, as today |
| A role that does not exist in this workspace, including a custom role of another workspace | `INVALID_ARGUMENT`; the message names the role |
| A role ID without the `roles/` prefix, such as `projectDeveloper` | `INVALID_ARGUMENT`; the message gives the form `roles/{role}` |
| `roles/workspaceAdmin`, `roles/workspaceDBA` or `roles/workspaceMember` | `INVALID_ARGUMENT`; the message names the role and says a workspace role cannot be requested in a project |

A refused request creates no issue and changes no member. The answer is the same whoever receives
the role, and whichever approval rule the workspace has.

## Compatibility

- The console's form needs no change: it never offered the refused roles.
- An API client that names a refused role now gets an error at `CreateIssue`. That includes a client
  that sends a role ID alone, which was accepted before: it must send `roles/{role}`, the form the
  API documents.
- Requests already filed, and roles already granted, are not touched. There is no migration.

## Scope

One PR, backend only.

- `backend/store/predefined_roles.go`: which predefined roles are workspace roles, beside the role
  constants.
- `backend/api/v1/issue_service.go`: the check, in the role request's part of `buildIssueMessage`.
- `backend/api/v1/issue_service_test.go`: each row of the table above through `CreateIssue`, against
  the metadata database. A refused request leaves no issue and the project's members as they were. A
  service account's request for a user is filed.

## Not in this PR

- The request's duration and the project's "Allow request role" setting: BYT-10841, which follows
  this PR because it changes the same code.
- Which requests need an approval, and what happens when no rule matches: unchanged.
- `SetIamPolicy`: unchanged.
