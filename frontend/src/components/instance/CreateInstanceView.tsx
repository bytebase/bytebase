import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { createBehaviorMetric } from "@/app/analytics/behavior";
import { behaviorAnalytics } from "@/app/analytics/provider";
import {
  InfoPanel,
  InfoPanelContent,
  InstanceFormBody,
  InstanceFormButtons,
  InstanceFormProvider,
  useInstanceFormContext,
} from "@/components/instance";
import type { InfoSection } from "@/components/instance/info-content";
import { SubscriptionLoadError } from "@/components/SubscriptionLoadError";
import { Alert, AlertActions } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { FormField, ResponsiveFormLayout } from "@/components/ui/form";
import { RadioGroup } from "@/components/ui/radio-group";
import { Separator } from "@/components/ui/separator";
import { useUnsavedChangesGuard } from "@/hooks/useUnsavedChangesGuard";
import { openAgentWithPrompt } from "@/modules/agent/logic/instanceConnectionHelp";
import { useAgentStore } from "@/modules/agent/store/agent";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import { Engine } from "@/types/proto-es/v1/common_pb";
import {
  DataSource_AuthenticationType,
  type Instance,
  Vendor,
} from "@/types/proto-es/v1/instance_service_pb";
import type { Project } from "@/types/proto-es/v1/project_service_pb";
import { isValidProjectName } from "@/types/v1/project";
import { extractGrpcErrorMessage } from "@/utils/connect";
import { ChoiceCard } from "./ChoiceCard";
import {
  CreateDataSourceExample,
  getGrantStatement,
} from "./CreateDataSourceExample";
import { NeonImportForm, NeonStepIndicator } from "./NeonImportForm";
import { NeonWarning } from "./NeonWarning";
import { neonLimitWarning, remainingInstanceCapacity } from "./neon-import";
import { AttemptedFields } from "./ValidationField";

const MIN_DOCKED_MAIN_WIDTH = 700;
const DOCKED_INFO_RAIL_WIDTH = 500;
const DOCKED_INFO_RAIL_GAP = 16;
const MIN_DOCKED_LAYOUT_WIDTH =
  MIN_DOCKED_MAIN_WIDTH + DOCKED_INFO_RAIL_WIDTH + DOCKED_INFO_RAIL_GAP;

interface CreateInstanceViewProps {
  parent?: string;
  project?: Project;
  onDismiss: () => void;
  onCreated: (instance: Instance) => void;
}

export function CreateInstanceView({
  parent,
  project,
  onDismiss,
  onCreated,
}: CreateInstanceViewProps) {
  const { t } = useTranslation();
  const isSaaSMode = useAppStore((state) => state.isSaaSMode());
  const sampleAvailable = useAppStore(
    (state) => state.serverInfo?.sample?.available ?? false
  );
  const sampleProvisioned = useAppStore(
    (state) => (state.serverInfo?.sample?.instances.length ?? 0) > 0
  );
  const totalInstanceCount = useAppStore((state) => state.totalInstanceCount());
  const subscriptionUnavailable = useAppStore((state) =>
    state.subscriptionUnavailable()
  );
  const canPrepareSampleProjectInstance =
    sampleAvailable &&
    !sampleProvisioned &&
    totalInstanceCount === 0 &&
    !!parent &&
    isValidProjectName(parent);

  // Refreshes during a partial import must not dismiss the results or draft.
  const checkedQuota = useRef(false);
  useEffect(() => {
    if (subscriptionUnavailable || checkedQuota.current) return;
    checkedQuota.current = true;
    const store = useAppStore.getState();
    if (store.instanceCountLimit() <= totalInstanceCount) {
      pushNotification({
        module: "bytebase",
        style: "CRITICAL",
        title: t("subscription.usage.instance-count.title"),
        description: t("subscription.usage.instance-count.runoutof", {
          count: totalInstanceCount,
          total: store.instanceCountLimit(),
        }),
      });
      onDismiss();
    }
  }, [onDismiss, subscriptionUnavailable, t, totalInstanceCount]);

  if (subscriptionUnavailable) return <SubscriptionLoadError />;

  return (
    <div className="h-full overflow-hidden">
      <InstanceFormProvider
        key={parent}
        parent={parent}
        project={project}
        onDismiss={onDismiss}
      >
        <CreateInstanceFormInner
          canPrepareSampleProjectInstance={canPrepareSampleProjectInstance}
          isSaaSMode={isSaaSMode}
          onCreated={onCreated}
          parent={parent}
        />
      </InstanceFormProvider>
    </div>
  );
}

function CreateInstanceFormInner({
  canPrepareSampleProjectInstance,
  isSaaSMode,
  onCreated,
  parent,
}: {
  canPrepareSampleProjectInstance: boolean;
  isSaaSMode: boolean;
  onCreated: (instance: Instance) => void;
  parent?: string;
}) {
  const { t } = useTranslation();
  const {
    basicInfo,
    adminDataSource,
    state,
    setState,
    project,
    onDismiss,
    valueChanged,
  } = useInstanceFormContext();
  const [method, setMethod] = useState<"discover" | "manual">("discover");
  const [neonStep, setNeonStep] = useState(0);
  const [neonBusy, setNeonBusy] = useState(false);
  const [neonDirty, setNeonDirty] = useState(false);
  const [footerSlot, setFooterSlot] = useState<HTMLDivElement | null>(null);
  const [feedbackSlot, setFeedbackSlot] = useState<HTMLDivElement | null>(null);
  const [hostNotFound, setHostNotFound] = useState(false);
  const [attempted, setAttempted] = useState<ReadonlySet<string>>();
  const [actionBarSlot, setActionBarSlot] = useState<HTMLDivElement | null>(
    null
  );
  const isNeon =
    basicInfo.engine === Engine.POSTGRES && basicInfo.vendor === Vendor.NEON;
  const showNeonImport = isNeon && method === "discover";
  const [created, setCreated] = useState<Instance>();
  // Only a completed creation may navigate without the discard warning.
  useUnsavedChangesGuard(
    !showNeonImport &&
      !created &&
      (valueChanged || neonDirty || state.isRequesting)
  );
  useEffect(() => {
    if (created) onCreated(created);
  }, [created, onCreated]);

  useEffect(() => {
    if (showNeonImport) setHostNotFound(false);
  }, [showNeonImport]);

  const hideNeonEntryHeader = showNeonImport && neonStep > 0;
  const neonCapacity = remainingInstanceCapacity({
    instanceCountLimit: useAppStore((state) => state.instanceCountLimit()),
    totalInstanceCount: useAppStore((state) => state.totalInstanceCount()),
  });
  const scrollRef = useRef<HTMLDivElement>(null);
  useEffect(() => {
    setAttempted(undefined);
  }, [basicInfo.engine, basicInfo.vendor]);
  useEffect(() => {
    if (!attempted) return;
    const options = scrollRef.current?.querySelector<HTMLDetailsElement>(
      "details[data-instance-options]"
    );
    if (
      options &&
      [...attempted].some(
        (key) =>
          key === "labels" ||
          key.startsWith("ssh") ||
          key.startsWith("extraConnectionParameters.")
      )
    ) {
      options.open = true;
    }
    const fields = scrollRef.current?.querySelectorAll<HTMLElement>(
      "[data-validation-field][data-invalid], [data-instance-metadata]"
    );
    const first = Array.from(fields ?? []).find(
      (field) =>
        attempted.has(
          field.dataset.validationField ?? field.dataset.instanceMetadata ?? ""
        ) && field.getClientRects().length
    );
    if (!first) return;
    const control =
      first.querySelector<HTMLElement>(
        first.dataset.validationField
          ? 'input:not([disabled], [type="hidden"]), textarea:not([disabled]), button[role="combobox"]:not([disabled])'
          : 'input[aria-invalid="true"]:enabled'
      ) ??
      (first.dataset.instanceMetadata === "resourceId"
        ? first.querySelector<HTMLButtonElement>("button:enabled")
        : null);
    (control ?? first).scrollIntoView({ block: "center" });
    control?.focus({ preventScroll: true });
  }, [attempted]);
  // Each wizard step opens at its top with focus on its heading.
  const shownStepRef = useRef(neonStep);
  useEffect(() => {
    const scroller = scrollRef.current;
    if (!scroller) return;
    scroller.scrollTop = 0;
    if (shownStepRef.current === neonStep) return;
    shownStepRef.current = neonStep;
    [...scroller.querySelectorAll<HTMLElement>("[data-step-heading]")]
      .find((heading) => !heading.closest("[hidden]"))
      ?.focus({ preventScroll: true });
  }, [neonStep]);
  // The discovery wizard stays mounted once opened, so its API key and
  // selections survive a switch to another method or hosting choice.
  const [neonVisited, setNeonVisited] = useState(false);
  useEffect(() => {
    if (isNeon) setNeonVisited(true);
  }, [isNeon]);
  const currentEngine = basicInfo.engine;
  const prepareSampleProjectInstance = useAppStore(
    (state) => state.prepareSampleProjectInstance
  );
  const [
    isPreparingSampleProjectInstance,
    setIsPreparingSampleProjectInstance,
  ] = useState(false);

  const handleAskAgent = useCallback((prompt?: string) => {
    if (prompt) {
      openAgentWithPrompt(prompt);
    } else {
      useAgentStore.getState().open();
    }
  }, []);

  const [activeInfoSection, setActiveInfoSection] = useState<
    InfoSection | undefined
  >();
  useEffect(() => {
    if (showNeonImport) {
      setActiveInfoSection(undefined);
    }
  }, [showNeonImport]);
  const layoutRef = useRef<HTMLDivElement>(null);
  const actionsRef = useRef<HTMLDivElement>(null);
  const [layoutWidth, setLayoutWidth] = useState(0);

  useEffect(() => {
    const el = layoutRef.current;
    if (!el) return;
    const observer = new ResizeObserver((entries) => {
      for (const entry of entries) {
        if (entry.target === scrollRef.current && actionsRef.current) {
          // Match the available width even when a classic scrollbar takes space.
          actionsRef.current.style.width = `${entry.contentRect.width}px`;
          continue;
        }
        setLayoutWidth(entry.contentRect.width);
      }
    });
    observer.observe(el);
    if (scrollRef.current) observer.observe(scrollRef.current);
    return () => observer.disconnect();
  }, []);

  const canUseDockedInfoLayout = layoutWidth >= MIN_DOCKED_LAYOUT_WIDTH;
  const showDockedInfoPanel = !!activeInfoSection && canUseDockedInfoLayout;
  const showOverlayInfoPanel = !!activeInfoSection && !canUseDockedInfoLayout;

  const layoutStyle = useMemo(() => {
    if (!canUseDockedInfoLayout || !showDockedInfoPanel) {
      return {
        gridTemplateColumns: "minmax(0, 1fr)",
        columnGap: "0rem",
      };
    }
    return {
      gridTemplateColumns: `minmax(${MIN_DOCKED_MAIN_WIDTH}px, 1fr) ${DOCKED_INFO_RAIL_WIDTH}px`,
      columnGap: `${DOCKED_INFO_RAIL_GAP}px`,
    };
  }, [canUseDockedInfoLayout, showDockedInfoPanel]);

  const infoPanelTitle = useMemo(() => {
    if (!activeInfoSection) return "";
    const titleMap: Record<InfoSection, string> = {
      host: t("instance.hostname"),
      port: t("instance.port"),
      authentication: t("instance.connection-info"),
      ssl: t("data-source.ssl-connection"),
      ssh: t("data-source.ssh-connection"),
      database: t("common.database"),
      "sync-databases": t("instance.sync-databases.sync-all"),
    };
    return titleMap[activeInfoSection] ?? "";
  }, [activeInfoSection, t]);

  const handleDockedInfoPanelOutsideClick = useCallback(
    (event: React.MouseEvent) => {
      if (!showDockedInfoPanel) return;
      const target = event.target;
      if (!(target instanceof Element)) return;
      if (target.closest("[data-info-panel-docked='true']")) return;
      setActiveInfoSection(undefined);
    },
    [showDockedInfoPanel]
  );

  const handleOpenInfoPanel = useCallback((section: InfoSection) => {
    setActiveInfoSection(section);
  }, []);

  const hasGuide =
    !isNeon &&
    adminDataSource &&
    adminDataSource.authenticationType !==
      DataSource_AuthenticationType.AZURE_IAM &&
    !!getGrantStatement(
      currentEngine,
      adminDataSource.type,
      adminDataSource.authenticationType
    );
  const guide = hasGuide && (
    <CreateDataSourceExample
      createInstanceFlag
      engine={currentEngine}
      dataSourceType={adminDataSource.type}
      authenticationType={adminDataSource.authenticationType}
    />
  );
  const sideGuide = hasGuide && (
    <CreateDataSourceExample
      createInstanceFlag
      panel
      engine={currentEngine}
      dataSourceType={adminDataSource.type}
      authenticationType={adminDataSource.authenticationType}
    />
  );

  const sampleActionDisabled =
    isPreparingSampleProjectInstance ||
    neonBusy ||
    state.isRequesting ||
    state.isTestingConnection;
  const handlePrepareSampleProjectInstance = useCallback(async () => {
    if (!parent || sampleActionDisabled) {
      return;
    }
    behaviorAnalytics.captureMetric(
      createBehaviorMetric("sample instance requested", {
        properties: { source: "instance_creation" },
      })
    );
    setIsPreparingSampleProjectInstance(true);
    setState((prev) => ({ ...prev, isRequesting: true }));
    try {
      setCreated(await prepareSampleProjectInstance(parent));
    } catch (error) {
      if (!layoutRef.current) return;
      pushNotification({
        module: "bytebase",
        style: "CRITICAL",
        title: t("instance.prepare-sample-instance-failed"),
        description: extractGrpcErrorMessage(error),
      });
    } finally {
      setIsPreparingSampleProjectInstance(false);
      setState((prev) => ({ ...prev, isRequesting: false }));
    }
  }, [parent, prepareSampleProjectInstance, sampleActionDisabled, setState, t]);

  return (
    <div
      ref={layoutRef}
      className="grid h-full w-full min-h-0 min-w-0"
      style={layoutStyle}
      onClick={handleDockedInfoPanelOutsideClick}
    >
      <div className="min-w-0 min-h-0 flex-1 flex flex-col">
        {/* Body */}
        <div
          ref={scrollRef}
          data-testid="instance-form-scroll"
          className="flex-1 min-h-0 overflow-auto"
        >
          <ResponsiveFormLayout
            layout="vertical"
            density="compact"
            className="mx-auto flex w-full max-w-5xl flex-col gap-y-4 px-page py-6 max-md:py-4"
          >
            <div className="@container flex min-w-0 flex-col gap-4 max-md:gap-2">
              {canPrepareSampleProjectInstance && !hideNeonEntryHeader && (
                <Alert
                  className="w-full"
                  title={t("instance.sample-project-instance-title")}
                  description={
                    isSaaSMode
                      ? t("instance.sample-project-instance-description")
                      : t(
                          "instance.sample-project-instance-description-self-host"
                        )
                  }
                  actions={
                    <AlertActions>
                      <Button
                        appearance="outline"
                        size="sm"
                        className="h-auto min-h-7 min-w-0 max-w-full justify-start bg-background py-1 text-left whitespace-normal wrap-anywhere"
                        disabled={sampleActionDisabled}
                        onClick={handlePrepareSampleProjectInstance}
                      >
                        {isPreparingSampleProjectInstance
                          ? t("instance.preparing-sample-instance")
                          : isSaaSMode
                            ? t("instance.use-sample-instance")
                            : t("instance.use-sample-instance-self-host")}
                      </Button>
                    </AlertActions>
                  }
                />
              )}
              <div
                className={
                  sideGuide && !showNeonImport
                    ? "grid grid-cols-1 items-start gap-8 @min-[960px]:grid-cols-[minmax(0,1fr)_18.5rem]"
                    : "flex w-full flex-col gap-4"
                }
              >
                <div
                  className={
                    showNeonImport
                      ? "flex min-w-0 flex-col gap-4"
                      : "min-w-0 rounded-sm border border-block-border bg-background"
                  }
                >
                  <div
                    hidden={hideNeonEntryHeader}
                    className={
                      showNeonImport
                        ? "flex w-full flex-col gap-4"
                        : "flex w-full flex-col gap-4 px-6 py-5 max-md:px-4 max-md:py-4"
                    }
                  >
                    <InstanceFormBody
                      engineOnly
                      disabled={neonBusy || state.isRequesting}
                    />
                    {isNeon && (
                      <>
                        <FormField title={t("instance.neon.method.title")}>
                          <RadioGroup
                            aria-label={t("instance.neon.method.title")}
                            value={method}
                            disabled={neonBusy || state.isRequesting}
                            onValueChange={(value) =>
                              setMethod(
                                value === "manual" ? "manual" : "discover"
                              )
                            }
                            className="grid w-full grid-cols-1 items-stretch gap-3 sm:grid-cols-2"
                          >
                            <ChoiceCard
                              value="discover"
                              title={t("instance.neon.method.discover")}
                              description={t(
                                "instance.neon.method.discover-help"
                              )}
                            />
                            <ChoiceCard
                              value="manual"
                              title={t("instance.neon.method.manual")}
                              description={t(
                                "instance.neon.method.manual-help"
                              )}
                            />
                          </RadioGroup>
                        </FormField>
                        {neonCapacity === 0 && (
                          <NeonWarning {...neonLimitWarning(t)} />
                        )}
                      </>
                    )}
                    {showNeonImport && (
                      <>
                        <Separator />
                        <NeonStepIndicator step={0} />
                        <h1 data-step-heading tabIndex={-1} className="sr-only">
                          {t("instance.neon.steps.connect")}
                        </h1>
                      </>
                    )}
                  </div>
                  {!showNeonImport && !hideNeonEntryHeader && <Separator />}
                  <div hidden={showNeonImport} inert={state.isRequesting}>
                    <AttemptedFields.Provider value={attempted}>
                      <InstanceFormBody
                        hideEngine
                        hostNotFound={hostNotFound}
                        setupGuide={guide}
                        hasSideGuide={!!sideGuide}
                        feedbackRef={setFeedbackSlot}
                        onOpenInfoPanel={handleOpenInfoPanel}
                        onAskAgent={() => handleAskAgent()}
                      />
                    </AttemptedFields.Provider>
                  </div>
                  {!showNeonImport && (
                    <InstanceFormButtons
                      inCard
                      feedbackContainer={feedbackSlot}
                      onInvalid={setAttempted}
                      onHostNotFound={setHostNotFound}
                      onReviewField={(field) => {
                        const selector = {
                          host: "#host",
                          authentication: [
                            "[data-connection-auth]:not(:disabled, [data-disabled])",
                            '[data-connection-primary-secret] input:enabled:not([type="hidden"])',
                            '[data-connection-default-credentials] [role="switch"]:not([data-disabled])',
                          ].join(", "),
                          tls: "[data-connection-tls]",
                          ssh: '[data-connection-ssh] [role="switch"]',
                        }[field];
                        const control =
                          scrollRef.current?.querySelector<HTMLElement>(
                            selector
                          );
                        const options = control?.closest("details");
                        if (options) options.open = true;
                        control?.scrollIntoView({ block: "center" });
                        control?.focus({ preventScroll: true });
                      }}
                      onCreated={setCreated}
                      onAskAgent={handleAskAgent}
                    />
                  )}
                  {(isNeon || neonVisited) && (
                    <div hidden={!showNeonImport} inert={state.isRequesting}>
                      <NeonImportForm
                        parent={parent}
                        project={project}
                        active={showNeonImport && !created}
                        hasManualDraft={valueChanged || state.isRequesting}
                        footerContainer={footerSlot}
                        actionBarContainer={actionBarSlot}
                        onDismiss={() => onDismiss?.()}
                        onStepChange={setNeonStep}
                        onBusyChange={setNeonBusy}
                        onDirtyChange={setNeonDirty}
                      />
                    </div>
                  )}
                </div>
                {sideGuide && !showNeonImport && (
                  <aside
                    aria-label={t("instance.before-connect")}
                    className="hidden min-w-0 @min-[960px]:sticky @min-[960px]:top-6 @min-[960px]:block"
                  >
                    {sideGuide}
                  </aside>
                )}
              </div>
            </div>
          </ResponsiveFormLayout>
        </div>

        <div
          ref={actionsRef}
          className="max-w-full shrink-0"
          hidden={!showNeonImport}
        >
          <div
            ref={setActionBarSlot}
            className="relative mx-auto w-full max-w-5xl"
          />
          <div ref={setFooterSlot} inert={state.isRequesting} />
        </div>
      </div>

      {/* Docked info panel */}
      <InfoPanel
        visible={showDockedInfoPanel}
        mode="docked"
        title={infoPanelTitle}
        onClose={() => setActiveInfoSection(undefined)}
      >
        {activeInfoSection && (
          <InfoPanelContent
            engine={currentEngine}
            section={activeInfoSection}
          />
        )}
      </InfoPanel>

      {/* Overlay info panel */}
      <InfoPanel
        visible={showOverlayInfoPanel}
        mode="overlay"
        title={infoPanelTitle}
        onClose={() => setActiveInfoSection(undefined)}
      >
        {activeInfoSection && (
          <InfoPanelContent
            engine={currentEngine}
            section={activeInfoSection}
          />
        )}
      </InfoPanel>
    </div>
  );
}
