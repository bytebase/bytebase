import { useEffect, useId, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { RouterLink } from "@/components/RouterLink";
import { Alert, AlertActions, AlertRetryButton } from "@/components/ui/alert";
import { Button, buttonVariants } from "@/components/ui/button";
import { Separator } from "@/components/ui/separator";
import { useTimeReading } from "@/hooks/useTimeReading";
import { AccessGrantsTable } from "@/modules/access-control/AccessGrantsTable";
import { useSQLEditorFeature } from "@/modules/sql-editor/hooks/useSQLEditorState";
import { getSQLEditorEditorState } from "@/modules/sql-editor/store/editor";
import { getSQLEditorTabsState } from "@/modules/sql-editor/store/tab";
import { useAppStore } from "@/stores/app";
import type { AccessGrant } from "@/types/proto-es/v1/access_grant_service_pb";
import { AccessGrant_Status } from "@/types/proto-es/v1/access_grant_service_pb";
import { DataSourceType } from "@/types/proto-es/v1/instance_service_pb";
import type { Project } from "@/types/proto-es/v1/project_service_pb";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import { isValidDatabaseName } from "@/types/v1/database";
import {
  type AccessGrantDisplayStatus,
  accessGrantExpirationReading,
  getAccessGrantDisplayStatus,
  getActiveAccessGrantDeadlineMs,
} from "@/utils/accessGrant";
import { extractDatabaseResourceName } from "@/utils/v1/database";
import { AccessGrantRequestDrawer } from "./AccessGrantRequestDrawer";

const previewIdentity = (
  project: string,
  user: { name?: string; email?: string; workspace?: string } | undefined,
  workspace: string
) =>
  JSON.stringify([
    project,
    user?.name,
    user?.email,
    user?.workspace,
    workspace,
  ]);

const ownsGrant = (grant: AccessGrant, project: string, email: string) =>
  Boolean(email) &&
  grant.name.startsWith(`${project}/accessGrants/`) &&
  grant.name.slice(`${project}/accessGrants/`.length).length > 0 &&
  !grant.name.slice(`${project}/accessGrants/`.length).includes("/") &&
  grant.creator === `users/${email}`;

const sameQueryScope = (left: AccessGrant, right: AccessGrant) =>
  left.name === right.name &&
  left.creator === right.creator &&
  left.query === right.query &&
  left.schema === right.schema &&
  left.container === right.container &&
  left.unmask === right.unmask &&
  left.export === right.export &&
  left.targets.length === right.targets.length &&
  left.targets.every((target, index) => target === right.targets[index]);

const hasValidQuery = (grant: AccessGrant, project: string, email: string) => {
  const deadline = getActiveAccessGrantDeadlineMs(grant);
  return (
    ownsGrant(grant, project, email) &&
    grant.status === AccessGrant_Status.ACTIVE &&
    deadline !== undefined &&
    Number.isFinite(deadline) &&
    deadline > Date.now() &&
    Boolean(grant.query.trim()) &&
    grant.targets.length > 0 &&
    grant.targets.every(
      (target) =>
        isValidDatabaseName(target) &&
        extractDatabaseResourceName(target).database === target &&
        (!target.startsWith("projects/") ||
          target.startsWith(`${project}/instances/`))
    )
  );
};

export function WelcomeAccessGrants({
  project,
  onViewAll,
}: {
  project: Project;
  onViewAll: (trigger: HTMLElement) => void;
}) {
  const user = useAppStore((state) => state.currentUser);
  const workspace = useAppStore((state) => state.workspaceResourceName());
  const hasJIT = useSQLEditorFeature(PlanFeature.FEATURE_JIT);
  if (!project.allowJustInTimeAccess || !hasJIT) return null;
  const identity = previewIdentity(project.name, user, workspace);
  return (
    <AccessGrantsOverview
      key={identity}
      identity={identity}
      project={project}
      email={user?.email ?? ""}
      onViewAll={onViewAll}
    />
  );
}

function AccessGrantsOverview({
  identity,
  project,
  email,
  onViewAll,
}: {
  identity: string;
  project: Project;
  email: string;
  onViewAll: (trigger: HTMLElement) => void;
}) {
  const { t } = useTranslation();
  const headingId = useId();
  const mounted = useRef(true);
  const opening = useRef(new Set<string>());
  const search = useAppStore((state) => state.searchMyAccessGrants);
  const hydrate = useAppStore((state) => state.getOrFetchDatabaseByName);
  const canCreate = useAppStore((state) =>
    state.hasProjectPermission(project, "bb.accessGrants.create")
  );
  const [attempt, setAttempt] = useState(0);
  const [preview, setPreview] = useState<{
    status: "loading" | "ready" | "error" | "unavailable";
    items: AccessGrant[];
  }>({ status: email ? "loading" : "unavailable", items: [] });
  const [showDrawer, setShowDrawer] = useState(false);
  const [openError, setOpenError] = useState(false);
  const [openingNames, setOpeningNames] = useState(new Set<string>());

  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);

  const isCurrent = () => {
    const app = useAppStore.getState();
    return (
      mounted.current &&
      Boolean(email) &&
      previewIdentity(
        getSQLEditorEditorState().project,
        app.currentUser,
        app.workspaceResourceName()
      ) === identity &&
      app.hasFeature(PlanFeature.FEATURE_JIT) &&
      (app.projectsByName[project.name] ?? project).allowJustInTimeAccess
    );
  };

  useEffect(() => {
    if (!email) return;
    let active = true;
    setPreview({ status: "loading", items: [] });
    void search(
      {
        parent: project.name,
        pageSize: 3,
        filter: { status: ["ACTIVE", "PENDING"] },
      },
      { byCaller: true }
    ).then(
      (response) => {
        if (!active || !isCurrent()) return;
        const items = response.accessGrants
          .filter((grant) => {
            const status = getAccessGrantDisplayStatus(grant);
            return (
              ownsGrant(grant, project.name, email) &&
              (status === "ACTIVE" || status === "PENDING")
            );
          })
          .slice(0, 3);
        setPreview({ status: "ready", items });
        const targets = items.flatMap((grant) => grant.targets.slice(0, 2));
        if (targets.length)
          void useAppStore
            .getState()
            .batchGetOrFetchDatabases(targets, true)
            .catch(() => {});
      },
      () => {
        if (active && isCurrent()) setPreview({ status: "error", items: [] });
      }
    );
    return () => {
      active = false;
    };
  }, [project.name, email, attempt, search]);

  const openQuery = async (snapshot: AccessGrant) => {
    if (!isCurrent() || opening.current.has(snapshot.name)) return;
    const current =
      useAppStore.getState().accessGrantsByName[snapshot.name] ?? snapshot;
    if (
      !hasValidQuery(current, project.name, email) ||
      !sameQueryScope(current, snapshot)
    ) {
      setOpenError(true);
      return;
    }
    opening.current.add(snapshot.name);
    setOpeningNames(new Set(opening.current));
    setOpenError(false);
    try {
      const response = await search(
        {
          parent: project.name,
          pageSize: 1,
          filter: { name: snapshot.name, status: ["ACTIVE"] },
        },
        { byCaller: true }
      );
      const fresh = response.accessGrants.find(
        (grant) => grant.name === snapshot.name
      );
      if (!isCurrent()) return;
      if (
        !fresh ||
        !hasValidQuery(fresh, project.name, email) ||
        !sameQueryScope(fresh, snapshot)
      )
        throw new Error("Grant is no longer current");
      const databases = await Promise.all(
        fresh.targets.map((target) => hydrate(target, true))
      );
      if (!isCurrent()) return;
      const latest =
        useAppStore.getState().accessGrantsByName[fresh.name] ?? fresh;
      if (
        !hasValidQuery(latest, project.name, email) ||
        !sameQueryScope(latest, fresh) ||
        databases.some(
          (database, index) =>
            database.name !== fresh.targets[index] ||
            database.project !== project.name
        )
      )
        throw new Error("Grant target or status changed");
      getSQLEditorTabsState().addTab(
        {
          statement: fresh.query,
          connection: {
            instance: extractDatabaseResourceName(fresh.targets[0]).instance,
            database: fresh.targets[0],
            schema: fresh.schema || undefined,
            table: fresh.container || undefined,
          },
          batchQueryContext: {
            databases: [...fresh.targets],
            dataSourceType: DataSourceType.READ_ONLY,
          },
        },
        true
      );
    } catch {
      if (isCurrent()) setOpenError(true);
    } finally {
      opening.current.delete(snapshot.name);
      if (mounted.current) setOpeningNames(new Set(opening.current));
    }
  };

  return (
    <section className="min-w-0 w-full" aria-labelledby={headingId}>
      <div className="mb-3 flex min-w-0 flex-wrap items-center justify-between gap-2">
        <h2
          id={headingId}
          className="min-w-0 break-words text-base font-semibold text-main"
        >
          {t("sql-editor.landing.my-access-grants")}
        </h2>
        <div className="flex flex-wrap items-center gap-2">
          {email && canCreate && (
            <Button
              appearance="outline"
              size="sm"
              onClick={() => {
                if (
                  isCurrent() &&
                  useAppStore
                    .getState()
                    .hasProjectPermission(project, "bb.accessGrants.create")
                )
                  setShowDrawer(true);
              }}
            >
              {t("sql-editor.request-access-grant")}
            </Button>
          )}
          <Button
            appearance="secondary"
            size="sm"
            disabled={!email}
            onClick={(event) => {
              if (isCurrent()) onViewAll(event.currentTarget);
            }}
          >
            {t("sql-editor.landing.view-all")}
          </Button>
        </div>
      </div>
      <Separator />
      {preview.status === "error" ? (
        <Alert
          variant="error"
          className="mt-3"
          actions={
            <AlertActions>
              <AlertRetryButton
                onClick={() => {
                  if (isCurrent()) setAttempt((value) => value + 1);
                }}
              >
                {t("common.retry")}
              </AlertRetryButton>
            </AlertActions>
          }
        >
          {t("sql-editor.landing.access-grants-error")}
        </Alert>
      ) : preview.status !== "ready" || !preview.items.length ? (
        preview.status === "loading" ? (
          <p role="status" className="py-4 text-sm text-control-light">
            {t("common.loading")}
          </p>
        ) : (
          <p className="py-4 text-sm text-control-light">
            {t(
              preview.status === "unavailable"
                ? "sql-editor.landing.unavailable"
                : "sql-editor.no-access-grants"
            )}
          </p>
        )
      ) : (
        <AccessGrantsTable
          rows={preview.items}
          actionsWidth={224}
          renderActions={(grant, { status }) => (
            <GrantActions
              grant={grant}
              status={status}
              project={project.name}
              email={email}
              opening={openingNames.has(grant.name)}
              onOpen={() => void openQuery(grant)}
              canNavigate={isCurrent}
            />
          )}
        />
      )}
      {openError && (
        <Alert variant="error" className="mt-3">
          {t("sql-editor.landing.open-query-error")}
        </Alert>
      )}
      {showDrawer && email && canCreate && (
        <AccessGrantRequestDrawer
          onClose={() => {
            setShowDrawer(false);
            if (isCurrent()) setAttempt((value) => value + 1);
          }}
        />
      )}
    </section>
  );
}

function GrantActions({
  grant,
  status,
  project,
  email,
  opening,
  onOpen,
  canNavigate,
}: {
  grant: AccessGrant;
  status: AccessGrantDisplayStatus;
  project: string;
  email: string;
  opening: boolean;
  onOpen: () => void;
  canNavigate: () => boolean;
}) {
  const { t } = useTranslation();
  const expired = useTimeReading(
    accessGrantExpirationReading,
    getActiveAccessGrantDeadlineMs(grant)
  );
  const issue =
    grant.issue.startsWith(`${project}/issues/`) &&
    !grant.issue.slice(`${project}/issues/`.length).includes("/") &&
    grant.issue.length > `${project}/issues/`.length
      ? grant.issue
      : "";
  return (
    <div className="flex min-w-0 flex-wrap justify-end gap-2">
      {status === "ACTIVE" &&
        !expired &&
        hasValidQuery(grant, project, email) && (
          <Button
            size="sm"
            appearance="outline"
            className="h-auto min-h-7 max-w-full whitespace-normal break-words py-1"
            disabled={opening}
            onClick={onOpen}
          >
            {t("sql-editor.landing.open-query")}
          </Button>
        )}
      {status === "PENDING" && issue && (
        <RouterLink
          to={`/${issue}`}
          className={buttonVariants({
            size: "sm",
            appearance: "outline",
            className:
              "h-auto min-h-7 max-w-full whitespace-normal break-words py-1",
          })}
          onClick={(event) => {
            if (!canNavigate()) event.preventDefault();
          }}
        >
          {t("sql-editor.landing.view-request")}
        </RouterLink>
      )}
    </div>
  );
}
