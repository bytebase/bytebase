import { create } from "@bufbuild/protobuf";
import { createContextValues } from "@connectrpc/connect";
import { Plus } from "lucide-react";
import {
  type ReactNode,
  useCallback,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import { useTranslation } from "react-i18next";
import { instanceServiceClientConnect } from "@/api";
import { silentContextKey } from "@/api/context-key";
import { Alert, AlertActions } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { ConfirmationPopover } from "@/components/ui/confirmation-popover";
import { FormFieldGroup } from "@/components/ui/form";
import { useAppStore } from "@/stores/app";
import { DATASOURCE_READONLY_USER_NAME } from "@/types";
import { Engine, State } from "@/types/proto-es/v1/common_pb";
import {
  DataSourceType,
  GetInstanceRequestSchema,
  Vendor,
} from "@/types/proto-es/v1/instance_service_pb";
import { CreateDataSourceExample } from "./CreateDataSourceExample";
import type { EditDataSource } from "./common";
import { createDataSourceDraft } from "./common";
import { DataSourceForm } from "./DataSourceForm";
import { useInstanceFormContext } from "./InstanceFormContext";
import type { InfoSection } from "./info-content";

interface DataSourceSectionProps {
  children?: ReactNode;
  hideOptions?: boolean;
  hideAuthentication?: boolean;
  onOpenInfoPanel?: (section: InfoSection) => void;
}

export function DataSourceSection({
  children,
  hideOptions = false,
  hideAuthentication = false,
  onOpenInfoPanel,
}: DataSourceSectionProps) {
  const { t } = useTranslation();
  const ctx = useInstanceFormContext();
  const tabsRef = useRef<HTMLDivElement>(null);
  const deleteAnchorRef = useRef<HTMLElement | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<{
    ds: EditDataSource;
    anchor: HTMLElement;
    instanceName: string;
    workspaceName: string | undefined;
    userName: string | undefined;
  } | null>(null);
  const scopeRef = useRef<AbortController | null>(null);
  const [uncertainRemovals, setUncertainRemovals] = useState(new Set<string>());
  const {
    instance,
    isCreating,
    allowEdit,
    basicInfo,
    dataSourceEditState,
    setDataSourceEditState,
    adminDataSource,
    editingDataSource,
    readonlyDataSourceList,
    hasReadOnlyDataSource,
    hasPermission,
    checkDataSource,
    isEditing,
  } = ctx;
  const instanceName = instance?.name;
  useLayoutEffect(() => {
    const scope = new AbortController();
    scopeRef.current = scope;
    setDeleteTarget(null);
    setUncertainRemovals(new Set());
    return () => scope.abort();
  }, [instanceName]);

  // Only the open tab renders its own field errors, and any data source that
  // fails the check disables Update from anywhere. Say which tab to open —
  // while there is an edit to save, which is when those buttons are on screen.
  const incompleteMarker = (ds: EditDataSource) =>
    !isEditing || checkDataSource([ds]) ? null : (
      <span className="ml-1 text-error" title={t("instance.open-data-source")}>
        *<span className="sr-only"> {t("instance.open-data-source")}</span>
      </span>
    );

  const allowUpdate = hasPermission("bb.instances.update");

  const handleCreateRODataSource = useCallback(() => {
    if (isCreating) return;
    const ds = {
      ...createDataSourceDraft(basicInfo.engine),
      type: DataSourceType.READ_ONLY,
      host: adminDataSource.host,
      port: adminDataSource.port,
      database: adminDataSource.database,
      username: DATASOURCE_READONLY_USER_NAME,
    };
    if (
      basicInfo.engine === Engine.POSTGRES &&
      basicInfo.vendor === Vendor.NEON
    ) {
      ds.useSsl = true;
      ds.verifyTlsCertificate = true;
    }
    if (
      basicInfo.engine === Engine.SPANNER ||
      basicInfo.engine === Engine.BIGQUERY
    ) {
      ds.projectId = adminDataSource.projectId;
      ds.instanceId = adminDataSource.instanceId;
    }
    setDataSourceEditState((prev) => ({
      dataSources: [...prev.dataSources, ds],
      editingDataSourceId: ds.id,
    }));
  }, [
    isCreating,
    adminDataSource,
    basicInfo.engine,
    basicInfo.vendor,
    setDataSourceEditState,
  ]);

  const removeLocalDataSource = useCallback(
    (id: string) => {
      setDataSourceEditState((prev) => {
        const dataSources = prev.dataSources.filter((d) => d.id !== id);
        let editingDataSourceId = prev.editingDataSourceId;
        if (id === editingDataSourceId) {
          const index = prev.dataSources.findIndex((d) => d.id === id);
          const siblingIndex = Math.min(index, dataSources.length - 1);
          editingDataSourceId = dataSources[siblingIndex]?.id;
        }
        return { dataSources, editingDataSourceId };
      });
    },
    [setDataSourceEditState]
  );

  const removalKey = deleteTarget
    ? JSON.stringify([
        deleteTarget.workspaceName,
        deleteTarget.userName,
        deleteTarget.ds.id,
      ])
    : null;
  const needsRemovalCheck = !!removalKey && uncertainRemovals.has(removalKey);

  const confirmRemoval = async () => {
    const signal = scopeRef.current?.signal;
    if (
      !signal ||
      signal.aborted ||
      !deleteTarget ||
      !removalKey ||
      !instance ||
      deleteTarget.instanceName !== instance.name ||
      instance.state !== State.ACTIVE ||
      !hasPermission("bb.instances.update")
    ) {
      return false;
    }
    const { ds, instanceName } = deleteTarget;
    const inCurrentScope = () => {
      const { workspace, currentUser } = useAppStore.getState();
      return (
        !signal.aborted &&
        deleteTarget.workspaceName === workspace?.name &&
        deleteTarget.userName === currentUser?.name
      );
    };
    if (
      !inCurrentScope() ||
      !readonlyDataSourceList.some(
        (current) => current.id === ds.id && !current.pendingCreate
      )
    ) {
      return false;
    }
    if (!needsRemovalCheck) {
      try {
        await useAppStore.getState().deleteDataSource(instance, ds);
        if (inCurrentScope()) removeLocalDataSource(ds.id);
        return;
      } catch {
        if (!inCurrentScope()) return false;
      }
    }

    // A missing or failed instance read does not tell us whether the write committed.
    setUncertainRemovals((prev) => new Set(prev).add(removalKey));
    const cached = useAppStore.getState().instancesByName[instanceName];
    const current = await instanceServiceClientConnect.getInstance(
      create(GetInstanceRequestSchema, { name: instanceName }),
      {
        signal,
        contextValues: createContextValues().set(silentContextKey, true),
      }
    );
    if (
      !inCurrentScope() ||
      current.name !== instanceName ||
      current.state !== State.ACTIVE ||
      !current.dataSources.some(
        (source) => source.type === DataSourceType.ADMIN
      )
    ) {
      return false;
    }
    setUncertainRemovals((prev) => {
      const next = new Set(prev);
      next.delete(removalKey);
      return next;
    });
    if (current.dataSources.some((source) => source.id === ds.id)) return false;

    // Preserve newer cache state if another operation updated it during readback.
    useAppStore.setState((state) =>
      state.instancesByName[instanceName] === cached
        ? {
            instancesByName: {
              ...state.instancesByName,
              [instanceName]: current,
            },
          }
        : state
    );
    removeLocalDataSource(ds.id);
  };

  const handleDataSourceChange = useCallback(
    (updated: EditDataSource) => {
      setDataSourceEditState((prev) => ({
        ...prev,
        dataSources: prev.dataSources.map((ds) =>
          ds.id === updated.id ? updated : ds
        ),
      }));
    },
    [setDataSourceEditState]
  );

  const handleTabChange = useCallback(
    (tabId: string | number | null) => {
      if (typeof tabId === "string") {
        setDataSourceEditState((prev) => ({
          ...prev,
          editingDataSourceId: tabId,
        }));
      }
    },
    [setDataSourceEditState]
  );

  // DynamoDB normally has a single admin data source, so the read-only
  // tabs are hidden unless a read-only data source already exists
  // (creatable via the API), which must stay reachable.
  const showDataSourceTabs =
    !isCreating &&
    (basicInfo.engine !== Engine.DYNAMODB || hasReadOnlyDataSource);

  const showROTips = showDataSourceTabs && !hasReadOnlyDataSource;

  return (
    <FormFieldGroup density="compact">
      {/* Data source tabs */}
      {showDataSourceTabs && (
        <div
          ref={tabsRef}
          className="flex items-center gap-x-2 border-b border-block-border"
        >
          <Button
            type="button"
            appearance="secondary"
            size="md"
            className={`h-auto pb-2 px-1 text-sm font-medium border-b-2 ${
              dataSourceEditState.editingDataSourceId === adminDataSource.id
                ? "border-accent text-accent"
                : "border-transparent text-control-light hover:text-main"
            }`}
            onClick={() => handleTabChange(adminDataSource.id)}
          >
            {t("common.admin")}
            {incompleteMarker(adminDataSource)}
          </Button>
          {readonlyDataSourceList.map((ds) => (
            <div key={ds.id} className="flex items-center">
              <Button
                type="button"
                appearance="secondary"
                size="md"
                className={`h-auto pb-2 px-1 text-sm font-medium border-b-2 ${
                  dataSourceEditState.editingDataSourceId === ds.id
                    ? "border-accent text-accent"
                    : "border-transparent text-control-light hover:text-main"
                }`}
                onClick={() => handleTabChange(ds.id)}
              >
                {t("common.read-only")}
                {incompleteMarker(ds)}
              </Button>
              {hasReadOnlyDataSource && (
                <Button
                  type="button"
                  appearance="secondary"
                  size="xs"
                  className="ml-1 h-auto pb-2 text-error hover:text-error-hover"
                  aria-label={t("data-source.delete-read-only-data-source")}
                  disabled={!allowUpdate}
                  onClick={(event) => {
                    if (ds.pendingCreate) removeLocalDataSource(ds.id);
                    else if (instanceName) {
                      const { workspace, currentUser } = useAppStore.getState();
                      deleteAnchorRef.current = event.currentTarget;
                      setDeleteTarget({
                        ds,
                        anchor: event.currentTarget,
                        instanceName,
                        workspaceName: workspace?.name,
                        userName: currentUser?.name,
                      });
                    }
                  }}
                >
                  ✕
                </Button>
              )}
            </div>
          ))}
          {!hasReadOnlyDataSource && (
            <span className="pb-2 px-1 text-sm text-control-light">
              {t("common.read-only")}
            </span>
          )}
          {allowEdit && (
            <Button
              type="button"
              appearance="secondary"
              size="md"
              className="h-auto px-1 pb-2 text-control-light hover:text-main"
              disabled={!allowUpdate}
              onClick={handleCreateRODataSource}
            >
              <Plus className="w-4 h-4" />
            </Button>
          )}
        </div>
      )}

      <ConfirmationPopover
        open={deleteTarget !== null}
        onOpenChange={(open) => {
          if (!open) setDeleteTarget(null);
        }}
        anchor={deleteTarget?.anchor}
        finalFocus={() =>
          deleteAnchorRef.current?.isConnected
            ? deleteAnchorRef.current
            : (tabsRef.current?.querySelector("button") ?? false)
        }
        title={t("data-source.delete-read-only-data-source")}
        description={
          needsRemovalCheck
            ? t("data-source.delete-read-only-data-source-unverified")
            : undefined
        }
        confirmLabel={t(needsRemovalCheck ? "common.refresh" : "common.delete")}
        variant={needsRemovalCheck ? "default" : "destructive"}
        disabled={!allowUpdate}
        onConfirm={confirmRemoval}
      />

      {showROTips && (
        <Alert
          variant="warning"
          description={t("data-source.no-read-only-data-source")}
          actions={
            <AlertActions>
              <Button
                appearance="outline"
                size="sm"
                onClick={handleCreateRODataSource}
              >
                {t("common.create")}
              </Button>
            </AlertActions>
          }
        />
      )}

      {!isCreating && editingDataSource && (
        <CreateDataSourceExample
          key={editingDataSource.id}
          engine={basicInfo.engine}
          dataSourceType={editingDataSource.type}
          authenticationType={editingDataSource.authenticationType}
          createInstanceFlag={false}
        />
      )}

      {children}

      {editingDataSource && (
        <DataSourceForm
          dataSource={editingDataSource}
          hideOptions={hideOptions}
          hideAuthentication={hideAuthentication}
          onDataSourceChange={handleDataSourceChange}
          onOpenInfoPanel={onOpenInfoPanel}
        />
      )}
    </FormFieldGroup>
  );
}
