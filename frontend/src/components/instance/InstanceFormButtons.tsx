import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { cloneDeep, isEqual } from "lodash-es";
import { Plug } from "lucide-react";
import { useLayoutEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { useTranslation } from "react-i18next";
import { createBehaviorMetric } from "@/app/analytics/behavior";
import { behaviorAnalytics } from "@/app/analytics/provider";
import { router } from "@/app/router";
import { INSTANCE_ROUTE_DETAIL } from "@/app/router/handles";
import { useHasInvalidSecretInputs } from "@/components/SecretInput";
import { Alert, AlertActions } from "@/components/ui/alert";
import {
  PREPARE_DATABASE_PRODUCT_INTRO,
  PREPARE_DATABASE_TRANSFER_TIP,
  PRODUCT_INTRO_QUERY_KEY,
  PRODUCT_INTRO_TIP_QUERY_KEY,
} from "@/lib/productIntro";
import { cn } from "@/lib/utils";
import { AgentHelpButton } from "@/modules/agent/components/AgentHelpButton";
import {
  buildInstanceConnectionHelpPrompt,
  sanitizeFailureMessage,
} from "@/modules/agent/logic/instanceConnectionHelp";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import { Engine } from "@/types/proto-es/v1/common_pb";
import type {
  DataSource,
  Instance,
} from "@/types/proto-es/v1/instance_service_pb";
import {
  DataSource_AuthenticationType,
  DataSourceType,
  InstanceSchema,
} from "@/types/proto-es/v1/instance_service_pb";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import {
  convertKVListToLabels,
  engineNameV1,
  extractInstanceResourceName,
} from "@/utils";
import { capacityFromError, capacityMessage } from "@/utils/capacity";
import { extractGrpcErrorMessage } from "@/utils/connect";
import { Button } from "../ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogTitle,
} from "../ui/dialog";
import { StickyActionFooter } from "../ui/sticky-action-footer";
import { isIAMAuthentication } from "./authentication";
import {
  type ConnectionFailureCategory,
  ConnectionRecovery,
} from "./ConnectionRecovery";
import type { EditDataSource } from "./common";
import {
  calcDataSourceUpdateMask,
  extractBasicInfo,
  extractDataSourceEditState,
  hasSslConfig,
} from "./common";
import { useInstanceFormContext } from "./InstanceFormContext";

interface InstanceFormButtonsProps {
  onHostNotFound?: (notFound: boolean) => void;
  onReviewField?: (field: "host" | "authentication" | "tls" | "ssh") => void;
  onInvalid?: (fields: ReadonlySet<string>) => void;
  feedbackContainer?: HTMLDivElement | null;
  inCard?: boolean;
  allowCancel?: boolean;
  onCreated?: (instance: Instance) => void;
  onUpdated?: (instance: Instance) => void;
  onAskAgent?: (prompt?: string) => void;
  className?: string;
  contentClassName?: string;
}

type ConnectionFailure = {
  message: string;
  failureCategory: ConnectionFailureCategory;
};

type ConnectionFailureDialogState = ConnectionFailure & { open: boolean };

function connectionFailureFeedback(
  { message, failureCategory }: ConnectionFailure,
  host?: string
): ConnectionFailure & { hostNotFound?: boolean } {
  const failure = { message: sanitizeFailureMessage(message), failureCategory };
  if (
    host === undefined ||
    (failureCategory !== "network_unreachable" && failureCategory !== "timeout")
  ) {
    return failure;
  }

  // Secret providers and IAM endpoints can fail before the driver contacts the database.
  const lookup = failure.message.match(
    /\b(?:lookup|enotfound|unknown host|could not translate host(?: name)?)[:\s]+["']?([^\s:"',;]+)/i
  );
  const missing =
    /no such host|unknown host|enotfound|name or service not known|could not translate host/i.test(
      failure.message
    );
  if (!lookup && !missing) {
    return failure;
  }
  const normalize = (name: string) =>
    name.trim().toLowerCase().replace(/\.$/, "");
  if (!host || !lookup || normalize(lookup[1]) !== normalize(host)) {
    return { ...failure, failureCategory: "unknown" };
  }
  return {
    ...failure,
    hostNotFound: missing && failureCategory === "network_unreachable",
  };
}

type InstanceCreationFailure = {
  title?: string;
  message: string;
  failureCode?: string;
};

const safeConnectFailureCodes = new Set([
  "AlreadyExists",
  "FailedPrecondition",
  "InvalidArgument",
  "PermissionDenied",
  "ResourceExhausted",
  "Unauthenticated",
  "Unavailable",
]);

const getSafeConnectFailureCode = (error: unknown) => {
  if (!(error instanceof ConnectError)) return undefined;
  const code = Code[error.code];
  return typeof code === "string" && safeConnectFailureCodes.has(code)
    ? code
    : undefined;
};

export function InstanceFormButtons({
  feedbackContainer,
  inCard = false,
  onHostNotFound,
  onReviewField,
  onInvalid,
  allowCancel = true,
  onCreated,
  onUpdated,
  onAskAgent,
  className,
  contentClassName,
}: InstanceFormButtonsProps) {
  const { t } = useTranslation();

  const hasInvalidSecretInputs = useHasInvalidSecretInputs();
  const context = useInstanceFormContext();
  const {
    state,
    setState,
    instance,
    isCreating,
    allowEdit,
    allowCreate,
    basicInfo,
    setBasicInfo,
    labelKVList,
    adminDataSource,
    editingDataSource,
    readonlyDataSourceList,
    setDataSourceEditState,
    resetDataSource,
    emitDataSourceReset,
    hasReadonlyReplicaFeature,
    setMissingFeature,
    testConnection,
    checkDataSource,
    extractDataSourceFromEdit,
    valueChanged,
    onDismiss,
    emitShowConnectionOptions,
    parent,
  } = context;

  const hasExternalSecretFeature = useAppStore((s) =>
    s.hasFeature(PlanFeature.FEATURE_EXTERNAL_SECRET_MANAGER)
  );
  const [connectionFailureDialogState, setConnectionFailureDialogState] =
    useState<ConnectionFailureDialogState>({
      open: false,
      message: "",
      failureCategory: "unknown",
    });
  const connectionFailureResolver = useRef<
    ((confirmed: boolean) => void) | undefined
  >(undefined);
  // Edits invalidate preflight checks, but only leaving the form invalidates
  // the outcome of a write already submitted to the server.
  const formRevision = useRef(0);
  useLayoutEffect(
    () => () => {
      formRevision.current++;
      connectionFailureResolver.current?.(false);
      connectionFailureResolver.current = undefined;
    },
    [instance?.name, parent]
  );
  const [testConnectionFailure, setTestConnectionFailure] = useState<
    ReturnType<typeof connectionFailureFeedback> | undefined
  >();
  const [createFailure, setCreateFailure] = useState<
    InstanceCreationFailure | undefined
  >();
  const [connected, setConnected] = useState(false);
  const feedbackRef = useRef<HTMLDivElement>(null);
  const connectionRevision = useRef(0);
  const draftRevision = useRef(0);

  // A response belongs to the draft that was tested, even if the user
  // switches back to the original values before the request finishes.
  useLayoutEffect(() => {
    setTestConnectionFailure(undefined);
    setConnected(false);
    return () => {
      connectionRevision.current++;
    };
  }, [
    editingDataSource,
    basicInfo.engine,
    basicInfo.vendor,
    parent,
    hasInvalidSecretInputs,
  ]);
  useLayoutEffect(() => {
    if (!isCreating) return;
    setCreateFailure(undefined);
    setConnectionFailureDialogState((current) =>
      current.open ? { ...current, open: false } : current
    );
    return () => {
      draftRevision.current++;
      connectionFailureResolver.current?.(false);
      connectionFailureResolver.current = undefined;
    };
  }, [
    isCreating,
    basicInfo,
    adminDataSource,
    labelKVList,
    allowCreate,
    parent,
    hasInvalidSecretInputs,
  ]);
  useLayoutEffect(() => {
    if (connected || testConnectionFailure || createFailure) {
      feedbackRef.current?.scrollIntoView?.({ block: "nearest" });
    }
  }, [connected, testConnectionFailure, createFailure]);

  const askAgentAboutFailure = (
    stage: "connection test" | "instance creation",
    failureCategory?: ConnectionFailureCategory,
    failureCode?: string,
    failureMessage?: string
  ) => {
    if (!onAskAgent) return;
    onAskAgent(
      buildInstanceConnectionHelpPrompt({
        engine: engineNameV1(basicInfo.engine),
        stage,
        failureCategory,
        failureCode,
        failureMessage,
      })
    );
  };

  const checkExternalSecretFeature = (dataSources: DataSource[]) => {
    if (hasExternalSecretFeature) return true;
    return dataSources.every(
      (ds) =>
        isIAMAuthentication(ds.authenticationType) ||
        (!ds.externalSecret && !/^{{.+}}$/.test(ds.password))
    );
  };

  const checkRODataSourceFeature = (inst: Instance) => {
    if (hasReadonlyReplicaFeature) return true;
    if (readonlyDataSourceList.length === 0) return true;

    const checkOne = (ds: EditDataSource) => {
      if (ds.pendingCreate) return false;
      const editing = extractDataSourceFromEdit(inst.engine, ds);
      const original = inst.dataSources.find((d) => d.id === ds.id);
      if (original) {
        const updateMask = calcDataSourceUpdateMask(editing, original, ds);
        if (updateMask.length > 0) return false;
      }
      return true;
    };
    return readonlyDataSourceList.every(checkOne);
  };

  const allowUpdate =
    !hasInvalidSecretInputs &&
    valueChanged &&
    !!basicInfo.title.trim() &&
    context.labelErrors.length === 0 &&
    checkDataSource([adminDataSource, ...readonlyDataSourceList]);

  const allowTestConnection =
    !hasInvalidSecretInputs &&
    allowEdit &&
    !!editingDataSource &&
    checkDataSource([editingDataSource]);

  const hasConfiguredConnectionOptions = (ds: EditDataSource): boolean => {
    const hasExtraParameters =
      Object.keys(ds.extraConnectionParameters ?? {}).length > 0;
    const hasSslConfigValue = hasSslConfig(ds);
    const hasSshConfig = !!(
      ds.sshHost ||
      ds.sshPort ||
      ds.sshUser ||
      ds.sshPassword ||
      ds.sshPrivateKey
    );
    return hasExtraParameters || hasSslConfigValue || hasSshConfig;
  };

  const maybeOpenConnectionOptions = (ds: EditDataSource) => {
    if (!hasConfiguredConnectionOptions(ds)) return;
    emitShowConnectionOptions();
  };

  const closeConnectionFailureDialog = (confirmed: boolean) => {
    setConnectionFailureDialogState({
      open: false,
      message: "",
      failureCategory: "unknown",
    });
    connectionFailureResolver.current?.(confirmed);
    connectionFailureResolver.current = undefined;
  };

  const confirmContinueWithConnectionFailure = async (
    message: string,
    failureCategory: ConnectionFailureCategory
  ): Promise<boolean> => {
    return await new Promise<boolean>((resolve) => {
      connectionFailureResolver.current?.(false);
      setConnectionFailureDialogState({
        open: true,
        message,
        failureCategory,
      });
      connectionFailureResolver.current = resolve;
    });
  };

  const getOriginalEditState = () => ({
    basicInfo: extractBasicInfo(instance),
    dataSources: extractDataSourceEditState(instance).dataSources,
  });

  const resetChanges = () => {
    const original = getOriginalEditState();
    setBasicInfo(cloneDeep(original.basicInfo));
    resetDataSource();
  };

  const buildCreateInstance = (): Instance => {
    const currentLabels = convertKVListToLabels(labelKVList, false);
    const inst: Instance = create(InstanceSchema, {
      ...basicInfo,
      labels: currentLabels,
      engineVersion: "",
      dataSources: [],
    });
    if (editingDataSource) {
      inst.dataSources = [
        extractDataSourceFromEdit(inst.engine, adminDataSource),
      ];
    }
    return inst;
  };

  const doCreate = async () => {
    if (!isCreating || !allowCreate || hasInvalidSecretInputs) return;

    const payload = buildCreateInstance();
    if (!checkExternalSecretFeature(payload.dataSources)) {
      setMissingFeature(PlanFeature.FEATURE_EXTERNAL_SECRET_MANAGER);
      return;
    }

    const revision = formRevision.current;
    setState((prev) => ({ ...prev, isRequesting: true }));
    let createdInstance: Instance;
    try {
      createdInstance = await useAppStore
        .getState()
        .createInstance(payload, false, { parent, report: { byCaller: true } });
    } catch (error) {
      if (revision !== formRevision.current) return;
      const field = context.resourceIdFieldRef.current;
      if (
        error instanceof ConnectError &&
        error.code === Code.AlreadyExists &&
        field &&
        field.resourceId === extractInstanceResourceName(payload.name)
      ) {
        field.addValidationError(
          t("resource-id.validation.duplicated", {
            resource: t("common.instance"),
          }),
          { focus: true }
        );
        return;
      }
      const capacity = capacityFromError(error);
      if (capacity) {
        const { title, help } = capacityMessage(t, capacity);
        setCreateFailure({
          title,
          message: [t("subscription.usage.exceeded", capacity), help].join(" "),
        });
        return;
      }
      setCreateFailure({
        message: sanitizeFailureMessage(extractGrpcErrorMessage(error)),
        failureCode: getSafeConnectFailureCode(error),
      });
      return;
    } finally {
      if (revision === formRevision.current) {
        setState((prev) => ({ ...prev, isRequesting: false }));
      }
    }

    if (revision !== formRevision.current) return;
    if (onCreated) {
      onCreated(createdInstance);
    } else {
      const instanceId = extractInstanceResourceName(createdInstance.name);
      router.push({
        name: INSTANCE_ROUTE_DETAIL,
        params: { instanceId },
        query: {
          syncingInstance: instanceId,
          [PRODUCT_INTRO_QUERY_KEY]: PREPARE_DATABASE_PRODUCT_INTRO,
          [PRODUCT_INTRO_TIP_QUERY_KEY]: PREPARE_DATABASE_TRANSFER_TIP,
        },
        hash: "databases",
      });
    }

    pushNotification({
      module: "bytebase",
      style: "SUCCESS",
      title: t("instance.successfully-created-instance-createdinstance-name", {
        0: createdInstance.title,
      }),
      description: parent
        ? t("db.syncing-databases-for-instance", {
            0: createdInstance.title,
          })
        : undefined,
    });
  };

  const tryCreate = async () => {
    if (!allowCreate || hasInvalidSecretInputs) return;
    const revision = draftRevision.current;
    setCreateFailure(undefined);
    setConnected(false);
    setTestConnectionFailure(undefined);
    behaviorAnalytics.captureMetric(
      createBehaviorMetric("instance create clicked", {
        routeId: router.currentRoute.value.name?.toString(),
        resource: parent,
      })
    );

    const editingDS = adminDataSource;
    const testResult = await testConnection(editingDS, true);
    if (revision !== draftRevision.current) return;
    if (testResult.success) {
      await doCreate();
    } else if (!testResult.isConnectionFailure) {
      setCreateFailure({
        title: t("instance.failed-to-connect-instance"),
        message: sanitizeFailureMessage(testResult.message),
      });
    } else {
      maybeOpenConnectionOptions(editingDS);
      const failure = connectionFailureFeedback(testResult, editingDS.host);
      const confirmed = await confirmContinueWithConnectionFailure(
        failure.message,
        failure.failureCategory
      );
      if (confirmed && revision === draftRevision.current) {
        await doCreate();
      }
    }
  };

  const updateEditState = (inst: Instance) => {
    setBasicInfo(extractBasicInfo(inst));
    const updatedEditState = extractDataSourceEditState(inst);
    setDataSourceEditState((prev) => {
      const newDataSources = updatedEditState.dataSources;
      const editingId =
        newDataSources.findIndex((ds) => ds.id === prev.editingDataSourceId) >=
        0
          ? prev.editingDataSourceId
          : updatedEditState.editingDataSourceId;
      return {
        dataSources: newDataSources,
        editingDataSourceId: editingId,
      };
    });
  };

  const doUpdate = async () => {
    const inst = instance;
    if (!inst || !allowUpdate) return;

    if (!checkRODataSourceFeature(inst)) {
      setMissingFeature(PlanFeature.FEATURE_INSTANCE_READ_ONLY_CONNECTION);
      return;
    }

    if (!checkExternalSecretFeature([adminDataSource])) {
      setMissingFeature(PlanFeature.FEATURE_EXTERNAL_SECRET_MANAGER);
      return;
    }

    if (
      !checkExternalSecretFeature([adminDataSource, ...readonlyDataSourceList])
    ) {
      setMissingFeature(PlanFeature.FEATURE_EXTERNAL_SECRET_MANAGER);
      return;
    }

    const pendingRequestRunners: (() => Promise<unknown>)[] = [];

    const maybeQueueUpdateInstanceBasicInfo = () => {
      const currentLabels = convertKVListToLabels(labelKVList, false);
      const instancePatch = create(InstanceSchema, {
        ...inst,
        ...basicInfo,
        labels: currentLabels,
      });
      const updateMask: string[] = [];
      if (instancePatch.title !== inst.title) updateMask.push("title");
      if (instancePatch.vendor !== inst.vendor) updateMask.push("vendor");
      if (instancePatch.externalLink !== inst.externalLink)
        updateMask.push("external_link");
      if (instancePatch.environment !== inst.environment)
        updateMask.push("environment");
      if (
        Number(instancePatch.syncInterval?.seconds || 0n) !==
        Number(inst.syncInterval?.seconds || 0n)
      ) {
        updateMask.push("sync_interval");
      }
      if (!isEqual(instancePatch.syncDatabases, inst.syncDatabases))
        updateMask.push("sync_databases");
      if (!isEqual(instancePatch.labels, inst.labels))
        updateMask.push("labels");
      if (updateMask.length === 0) return;

      pendingRequestRunners.push(() =>
        useAppStore
          .getState()
          .updateInstance(instancePatch, updateMask)
          .then(() => {
            if (updateMask.includes("sync_databases")) {
              return refreshInstanceDatabases(instancePatch.name);
            }
          })
      );
    };

    const refreshInstanceDatabases = async (instanceName: string) => {
      await useAppStore.getState().syncInstance(instanceName, true);
      useAppStore.getState().removeCacheByInstance(instanceName);
    };

    const maybeQueueUpdateDataSource = async (
      editing: DataSource,
      original: DataSource | undefined,
      editState: EditDataSource
    ): Promise<boolean | undefined> => {
      if (!original) return;
      const updateMask = calcDataSourceUpdateMask(editing, original, editState);
      if (updateMask.length === 0) return;

      const testResult = await testConnection(editState, true);
      if (!testResult.success) {
        maybeOpenConnectionOptions(editState);
        const continueAnyway = await confirmContinueWithConnectionFailure(
          testResult.message,
          testResult.failureCategory
        );
        if (!continueAnyway) return true;
      }

      pendingRequestRunners.push(() =>
        useAppStore.getState().updateDataSource({
          instance: inst.name,
          dataSource: editing,
          updateMask,
        })
      );
    };

    const maybeQueueUpdateAdminDataSource = async () => {
      const original = inst.dataSources.find(
        (ds) => ds.type === DataSourceType.ADMIN
      );
      const editing = extractDataSourceFromEdit(inst.engine, adminDataSource);
      return await maybeQueueUpdateDataSource(
        editing,
        original,
        adminDataSource
      );
    };

    const maybeQueueUpsertReadonlyDataSources = async (): Promise<
      boolean | undefined
    > => {
      if (readonlyDataSourceList.length === 0) return false;

      for (let i = 0; i < readonlyDataSourceList.length; i++) {
        const editingDS = readonlyDataSourceList[i];
        const patch = extractDataSourceFromEdit(inst.engine, editingDS);

        if (editingDS.pendingCreate) {
          const testResult = await testConnection(editingDS, true);
          if (!testResult.success) {
            maybeOpenConnectionOptions(editingDS);
            const continueAnyway = await confirmContinueWithConnectionFailure(
              testResult.message,
              testResult.failureCategory
            );
            if (!continueAnyway) return true;
          }
          pendingRequestRunners.push(() =>
            useAppStore.getState().createDataSource({
              instance: inst.name,
              dataSource: patch,
            })
          );
        } else {
          const original = inst.dataSources.find(
            (ds) => ds.id === editingDS.id
          );
          const blocked = await maybeQueueUpdateDataSource(
            patch,
            original,
            editingDS
          );
          if (blocked) return true;
        }
      }
    };

    // Prepare pending request runners
    maybeQueueUpdateInstanceBasicInfo();
    if (await maybeQueueUpdateAdminDataSource()) return;
    if (await maybeQueueUpsertReadonlyDataSources()) return;

    if (pendingRequestRunners.length === 0) return;

    setState((prev) => ({ ...prev, isRequesting: true }));
    try {
      for (let i = 0; i < pendingRequestRunners.length; i++) {
        await pendingRequestRunners[i]();
      }

      const updatedInstance = useAppStore
        .getState()
        .getInstanceByName(inst.name);
      updateEditState(updatedInstance);
      emitDataSourceReset();
      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: t("instance.successfully-updated-instance-instance-name", {
          0: updatedInstance.title,
        }),
      });

      if (onUpdated) {
        onUpdated(updatedInstance);
      }
    } finally {
      setState((prev) => ({ ...prev, isRequesting: false }));
    }
  };

  const testConnectionForCurrentEditingDS = async () => {
    if (!editingDataSource || !allowTestConnection) return;
    const revision = connectionRevision.current;
    setCreateFailure(undefined);
    setConnected(false);
    setTestConnectionFailure(undefined);
    behaviorAnalytics.captureMetric(
      createBehaviorMetric("instance connection test clicked", {
        routeId: router.currentRoute.value.name?.toString(),
      })
    );

    const testResult = await testConnection(editingDataSource, isCreating);
    if (revision !== connectionRevision.current) return;
    if (isCreating && testResult.success) setConnected(true);
    if (!testResult.success) {
      setTestConnectionFailure(
        connectionFailureFeedback(
          testResult,
          isCreating ? editingDataSource.host : undefined
        )
      );
      maybeOpenConnectionOptions(editingDataSource);
    }
  };

  const category = isCreating
    ? testConnectionFailure?.failureCategory
    : undefined;
  const networkFailure =
    (category === "network_unreachable" || category === "timeout") &&
    basicInfo.engine !== Engine.SPANNER &&
    basicInfo.engine !== Engine.BIGQUERY &&
    !!editingDataSource?.host &&
    !(editingDataSource.sshEnabled ?? !!editingDataSource.sshHost) &&
    !editingDataSource.srv;
  const hostNotFound = networkFailure && !!testConnectionFailure?.hostNotFound;
  const passwordAuth =
    editingDataSource?.authenticationType ===
    DataSource_AuthenticationType.PASSWORD;
  const canSetUpTunnel =
    networkFailure &&
    passwordAuth &&
    context.specs.showSSH &&
    !context.hideAdvancedFeatures &&
    basicInfo.engine !== Engine.DYNAMODB;
  const canReviewTls =
    category === "ssl_tls_failed" &&
    context.specs.showSSL &&
    (passwordAuth || editingDataSource?.useSsl);
  useLayoutEffect(() => {
    onHostNotFound?.(hostNotFound);
  }, [hostNotFound, onHostNotFound]);

  const testConnectionFeedback = testConnectionFailure && (
    <div
      className={cn(
        "bg-background py-3",
        !isCreating && "border-t border-block-border"
      )}
    >
      <div
        className={
          feedbackContainer
            ? undefined
            : cn("px-(--page-inset)", contentClassName)
        }
      >
        <ConnectionRecovery
          category={testConnectionFailure.failureCategory}
          compact={isCreating}
          hostNotFound={hostNotFound}
          refused={
            networkFailure &&
            testConnectionFailure.failureCategory === "network_unreachable" &&
            /connection refused|econnrefused/i.test(
              testConnectionFailure.message
            )
          }
          className="max-w-3xl"
          evidence={
            <p
              className="mt-2 whitespace-pre-wrap wrap-anywhere text-main"
              data-agent-sensitive
            >
              {testConnectionFailure.message}
            </p>
          }
          actions={
            <>
              {networkFailure && !hostNotFound && onReviewField && (
                <Button
                  size="sm"
                  appearance="outline"
                  onClick={() => onReviewField("host")}
                >
                  {t("instance.review-host")}
                </Button>
              )}
              {canSetUpTunnel && onReviewField && (
                <Button
                  size="sm"
                  appearance="outline"
                  onClick={() => onReviewField("ssh")}
                >
                  {t("instance.set-up-ssh-tunnel")}
                </Button>
              )}
              {category === "auth_failed" && onReviewField && (
                <Button
                  size="sm"
                  appearance="outline"
                  onClick={() => onReviewField("authentication")}
                >
                  {t("instance.review-authentication")}
                </Button>
              )}
              {canReviewTls && onReviewField && (
                <Button
                  size="sm"
                  appearance="outline"
                  onClick={() => onReviewField("tls")}
                >
                  {t("instance.review-tls")}
                </Button>
              )}
              {onAskAgent && (
                <AgentHelpButton
                  size={isCreating ? "sm" : "md"}
                  onClick={() =>
                    askAgentAboutFailure(
                      "connection test",
                      testConnectionFailure.failureCategory,
                      undefined,
                      testConnectionFailure.message
                    )
                  }
                >
                  {t("instance.ask-agent-about-error")}
                </AgentHelpButton>
              )}
            </>
          }
        />
      </div>
    </div>
  );

  const createFailureFeedback = createFailure && (
    <div className="py-3">
      <Alert
        variant="error"
        title={createFailure.title ?? t("instance.create-failed")}
        description={<span data-agent-sensitive>{createFailure.message}</span>}
        actions={
          onAskAgent ? (
            <AlertActions>
              <AgentHelpButton
                size="md"
                onClick={() =>
                  askAgentAboutFailure(
                    "instance creation",
                    undefined,
                    createFailure.failureCode,
                    createFailure.message
                  )
                }
              >
                {t("instance.ask-agent-about-error")}
              </AgentHelpButton>
            </AlertActions>
          ) : undefined
        }
      />
    </div>
  );

  const connectionFailureDialog = (
    <Dialog
      open={connectionFailureDialogState.open}
      onOpenChange={(next) => {
        if (!next) {
          closeConnectionFailureDialog(false);
        }
      }}
    >
      <DialogContent className="w-[calc(100vw-2rem)] max-w-2xl max-h-[calc(100dvh-2rem)]">
        <DialogTitle>{t("instance.failed-to-connect-instance")}</DialogTitle>
        <ConnectionRecovery
          category={connectionFailureDialogState.failureCategory}
          className="mt-4"
          evidence={
            <DialogDescription
              className="mt-2 whitespace-pre-wrap wrap-anywhere text-main"
              data-agent-sensitive
            >
              {t("instance.unable-to-connect", {
                0: connectionFailureDialogState.message,
              })}
            </DialogDescription>
          }
          actions={
            onAskAgent ? (
              <AgentHelpButton
                onClick={() => {
                  closeConnectionFailureDialog(false);
                  askAgentAboutFailure(
                    "connection test",
                    connectionFailureDialogState.failureCategory,
                    undefined,
                    connectionFailureDialogState.message
                  );
                }}
              >
                {t("instance.ask-agent-about-error")}
              </AgentHelpButton>
            ) : undefined
          }
        />
        <DialogFooter>
          <Button
            appearance="outline"
            onClick={() => closeConnectionFailureDialog(false)}
          >
            {t("common.cancel")}
          </Button>
          <Button onClick={() => closeConnectionFailureDialog(true)}>
            {t("common.continue-anyway")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );

  if (isCreating) {
    const busy = state.isRequesting || state.isTestingConnection;
    const invalidId = context.resourceIdValidated === false;
    const invalidLabels = context.labelErrors.length > 0;
    const reviewFields = (includeMetadata: boolean) => {
      const fields = new Set(
        Object.keys(context.getDataSourceErrors(adminDataSource))
      );
      if (includeMetadata) {
        if (!basicInfo.title.trim()) fields.add("title");
        else if (invalidId) fields.add("resourceId");
        if (invalidLabels) fields.add("labels");
      }
      onInvalid?.(fields);
    };
    const canReviewConnection =
      !!onInvalid &&
      !!editingDataSource &&
      allowEdit &&
      !hasInvalidSecretInputs;
    const canReviewCreate =
      canReviewConnection &&
      context.hasPermission("bb.instances.create") &&
      (!allowTestConnection ||
        !basicInfo.title.trim() ||
        invalidId ||
        invalidLabels);
    const feedback = (connected ||
      testConnectionFeedback ||
      createFailureFeedback) && (
      <div ref={feedbackRef}>
        {connected && (
          <div className="py-3">
            <Alert
              role="status"
              title={t("instance.successfully-connected-instance")}
            />
          </div>
        )}
        {testConnectionFeedback}
        {createFailureFeedback}
      </div>
    );
    const cancelButton = allowCancel && (
      <Button
        appearance={inCard ? "ghost" : "outline"}
        disabled={state.isRequesting || state.isTestingConnection}
        onClick={() => onDismiss?.()}
      >
        {t("common.cancel")}
      </Button>
    );
    const primaryActions = (
      <>
        <Button
          appearance={inCard ? "outline" : "secondary"}
          disabled={busy || (!allowTestConnection && !canReviewConnection)}
          onClick={
            allowTestConnection
              ? testConnectionForCurrentEditingDS
              : () => reviewFields(false)
          }
        >
          {inCard && <Plug className="size-4 shrink-0" aria-hidden="true" />}
          {state.isTestingConnection
            ? t("instance.testing-connection")
            : t("instance.test-connection")}
        </Button>
        <Button
          disabled={
            busy || hasInvalidSecretInputs || (!allowCreate && !canReviewCreate)
          }
          onClick={allowCreate ? tryCreate : () => reviewFields(true)}
        >
          {state.isRequesting
            ? parent
              ? t("instance.connecting-database-to-project")
              : t("common.creating")
            : t("common.add-instance")}
        </Button>
      </>
    );
    return (
      <>
        {connectionFailureDialog}
        {feedbackContainer
          ? createPortal(feedback, feedbackContainer)
          : feedback}
        {inCard ? (
          <div
            data-slot="instance-card-footer"
            className={cn(
              "flex flex-wrap items-center justify-between gap-2 rounded-b-sm border-t border-block-border bg-control-bg/50 px-6 py-4 max-md:px-4",
              className
            )}
          >
            <div className="flex items-center gap-2">{cancelButton}</div>
            <div className="ml-auto flex flex-wrap items-center gap-2">
              {primaryActions}
            </div>
          </div>
        ) : (
          <StickyActionFooter
            className={className}
            contentClassName={contentClassName}
            left={<>{cancelButton}</>}
            right={primaryActions}
          />
        )}
      </>
    );
  }

  if (!instance) return null;
  if ((!valueChanged && !hasInvalidSecretInputs) || !allowEdit) return null;

  return (
    <>
      {connectionFailureDialog}
      {testConnectionFeedback}
      <StickyActionFooter
        className={className}
        contentClassName={contentClassName}
        left={
          <Button
            appearance="outline"
            disabled={state.isTestingConnection}
            onClick={resetChanges}
          >
            {t("common.cancel")}
          </Button>
        }
        right={
          <>
            <Button
              appearance="secondary"
              disabled={
                !allowTestConnection ||
                state.isRequesting ||
                state.isTestingConnection
              }
              onClick={testConnectionForCurrentEditingDS}
            >
              {state.isTestingConnection
                ? t("instance.testing-connection")
                : t("instance.test-connection")}
            </Button>
            <Button
              disabled={
                !allowUpdate || state.isRequesting || state.isTestingConnection
              }
              onClick={doUpdate}
            >
              {state.isRequesting ? t("common.updating") : t("common.update")}
            </Button>
          </>
        }
      />
    </>
  );
}
