import { Code, ConnectError } from "@connectrpc/connect";
import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import { useTranslation } from "react-i18next";
import { PermissionGuard } from "@/components/PermissionGuard";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { StickyActionFooter } from "@/components/ui/sticky-action-footer";
import { WorkspacePageLayout } from "@/components/WorkspacePageLayout";
import { useServerState } from "@/hooks/useAppState";
import { useUnsavedChangesGuard } from "@/hooks/useUnsavedChangesGuard";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import { hasWorkspacePermissionV2 } from "@/utils";
import { AccountSection } from "./AccountSection";
import { AIAugmentationSection } from "./AIAugmentationSection";
import { AnnouncementSection } from "./AnnouncementSection";
import { AuditLogSection } from "./AuditLogSection";
import { BrandingSection } from "./BrandingSection";
import { DangerZoneSection } from "./DangerZoneSection";
import { GeneralSection } from "./GeneralSection";
import { ProductImprovementSection } from "./ProductImprovementSection";
import { SecuritySection } from "./SecuritySection";
import { SQLEditorSection } from "./SQLEditorSection";
import { TaskRunLogSection } from "./TaskRunLogSection";
import type { SectionHandle } from "./useSettingSection";

interface SavedSection {
  name: string;
  handle: SectionHandle;
  isLog?: boolean;
}

interface SaveFeedback {
  failed: { name: string; detail?: string }[];
  uncertain: string[];
  partial: boolean;
  restart: boolean;
}

function isUnconfirmed(error: unknown) {
  return (
    !(error instanceof ConnectError) ||
    [
      Code.Canceled,
      Code.Unknown,
      Code.DeadlineExceeded,
      Code.Internal,
      Code.Unavailable,
      Code.DataLoss,
    ].includes(error.code)
  );
}

export function GeneralPage() {
  const { t } = useTranslation();
  const { isSaaSMode } = useServerState();
  const canEditProfile = hasWorkspacePermissionV2(
    "bb.settings.setWorkspaceProfile"
  );

  const generalRef = useRef<SectionHandle>(null);
  const brandingRef = useRef<SectionHandle>(null);
  const accountRef = useRef<SectionHandle>(null);
  const securityRef = useRef<SectionHandle>(null);
  const sqlEditorRef = useRef<SectionHandle>(null);
  const aiRef = useRef<SectionHandle>(null);
  const announcementRef = useRef<SectionHandle>(null);
  const productImprovementRef = useRef<SectionHandle>(null);
  const auditLogRef = useRef<SectionHandle>(null);
  const taskRunLogRef = useRef<SectionHandle>(null);

  // Dirty state: sections call onDirtyChange to trigger a re-render,
  // which re-evaluates isDirty from all refs.
  const [, setDirtyKey] = useState(0);
  const onDirtyChange = useCallback(() => setDirtyKey((k) => k + 1), []);

  const allRefs = [
    generalRef,
    brandingRef,
    accountRef,
    securityRef,
    sqlEditorRef,
    aiRef,
    announcementRef,
    taskRunLogRef,
    productImprovementRef,
    auditLogRef,
  ];

  const isDirty = allRefs.some((ref) => ref.current?.isDirty());
  const [saving, setSaving] = useState(false);
  const [feedback, setFeedback] = useState<SaveFeedback>();
  const footer = useRef<HTMLDivElement>(null);
  const message = useRef<HTMLDivElement>(null);

  useLayoutEffect(() => {
    const actions = footer.current;
    const main = actions?.closest<HTMLElement>("#bb-layout-main");
    if (!actions || !main) return;
    const notice = message.current;
    const form = actions.parentElement!;
    const measure = () => {
      const height = actions.offsetHeight;
      const pin =
        notice && height + notice.offsetHeight <= main.clientHeight / 2;
      if (notice) {
        notice.style.position = pin ? "sticky" : "static";
        notice.style.bottom = `${height}px`;
      }
      // Only fields need clearance; applying scroll padding to the pane also scrolls the sticky buttons.
      form.style.setProperty(
        "--settings-clearance",
        `${height + (pin ? notice.offsetHeight : 0)}px`
      );
    };
    measure();
    if (notice?.style.position === "static")
      notice.scrollIntoView({ block: "nearest" });
    const observer = new ResizeObserver(measure);
    observer.observe(actions);
    observer.observe(main);
    if (notice) observer.observe(notice);
    return () => {
      observer.disconnect();
      form.style.removeProperty("--settings-clearance");
    };
  }, [isDirty, feedback]);

  const clearFeedback = useCallback(() => {
    if (feedback?.restart) {
      pushNotification({
        module: "bytebase",
        style: "INFO",
        title: t("settings.general.workspace.log-replica-restart"),
        manualHide: true,
      });
    }
    setFeedback(undefined);
  }, [feedback, t]);

  useEffect(() => {
    // The user can also restore the original field values without clicking Cancel.
    if (!saving && !isDirty && feedback && !feedback.uncertain.length) {
      clearFeedback();
    }
  }, [saving, isDirty, feedback, clearFeedback]);

  const handleRevert = useCallback(() => {
    clearFeedback();
    for (const ref of allRefs) {
      ref.current?.revert();
    }
    setDirtyKey((k) => k + 1);
  }, [clearFeedback]);

  const handleUpdate = useCallback(async () => {
    if (saving) return;
    setSaving(true);
    setFeedback(undefined);
    const sections: SavedSection[] = [
      { name: t("common.general"), handle: generalRef.current! },
      {
        name: t("settings.general.workspace.branding"),
        handle: brandingRef.current!,
      },
      {
        name: t("settings.general.workspace.account"),
        handle: accountRef.current!,
      },
      {
        name: t("settings.general.workspace.security"),
        handle: securityRef.current!,
      },
      { name: t("sql-editor.self"), handle: sqlEditorRef.current! },
      {
        name: t("settings.general.workspace.ai-assistant.self"),
        handle: aiRef.current!,
      },
      {
        name: t("settings.general.workspace.announcement.self"),
        handle: announcementRef.current!,
      },
    ];
    if (taskRunLogRef.current) {
      sections.push({
        name: t("settings.general.workspace.task-run-log.self"),
        handle: taskRunLogRef.current,
      });
    }
    if (productImprovementRef.current) {
      sections.push({
        name: t("settings.general.workspace.product-improvement.self"),
        handle: productImprovementRef.current,
      });
    }
    if (auditLogRef.current) {
      sections.push({
        name: t("settings.general.workspace.log"),
        handle: auditLogRef.current,
        isLog: true,
      });
    }

    const failed: SaveFeedback["failed"] = [];
    const uncertain: string[] = [];
    let totalCount = 0;
    let logSaved = false;
    for (const { name, handle, isLog } of sections) {
      if (handle.isDirty()) {
        totalCount++;
        try {
          await handle.update();
          logSaved ||= !!isLog;
        } catch (error) {
          if (isUnconfirmed(error)) {
            uncertain.push(name);
          } else {
            const validation =
              error instanceof ConnectError &&
              error.code === Code.InvalidArgument
                ? error.rawMessage.trim()
                : undefined;
            // NormalizeExternalURL echoes the full rejected URL, including any credentials.
            const detail = validation?.startsWith("invalid external url:")
              ? t("settings.general.workspace.external-url.invalid")
              : validation;
            failed.push({ name, detail });
          }
        }
      }
    }
    // Log settings apply only on the replica that served the update.
    const needRestart =
      feedback?.restart ||
      (logSaved && !!useAppStore.getState().subscription?.ha);
    const failures = failed.length + uncertain.length;
    if (failures) {
      setFeedback({
        failed,
        uncertain,
        partial: failures < totalCount,
        restart: needRestart,
      });
    } else if (totalCount > 0) {
      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: t("settings.general.workspace.config-updated"),
        description: needRestart
          ? t("settings.general.workspace.log-replica-restart")
          : undefined,
        manualHide: needRestart,
      });
    }
    setSaving(false);
    setDirtyKey((k) => k + 1);
  }, [t, saving, feedback?.restart]);

  // Route change guard — both browser close and in-app navigation
  useUnsavedChangesGuard(isDirty);

  // Hash scroll on mount
  useEffect(() => {
    if (location.hash) {
      document.body.querySelector(location.hash)?.scrollIntoView();
    }
  }, []);

  return (
    <WorkspacePageLayout
      paddedSections
      className="divide-y divide-block-border [&_[data-slot=form-section-content]]:pe-0! [&_section_:focus]:scroll-mb-(--settings-clearance)"
    >
      <GeneralSection
        ref={generalRef}
        title={t("common.general")}
        onDirtyChange={onDirtyChange}
      />
      <BrandingSection
        ref={brandingRef}
        title={t("settings.general.workspace.branding")}
        onDirtyChange={onDirtyChange}
      />
      <AccountSection
        ref={accountRef}
        title={t("settings.general.workspace.account")}
        onDirtyChange={onDirtyChange}
      />
      <SecuritySection
        ref={securityRef}
        title={t("settings.general.workspace.security")}
        onDirtyChange={onDirtyChange}
      />
      <SQLEditorSection
        ref={sqlEditorRef}
        title={t("sql-editor.self")}
        onDirtyChange={onDirtyChange}
      />
      <AIAugmentationSection
        ref={aiRef}
        title={t("settings.general.workspace.ai-assistant.self")}
        onDirtyChange={onDirtyChange}
      />
      <AnnouncementSection
        ref={announcementRef}
        title={t("settings.general.workspace.announcement.self")}
        onDirtyChange={onDirtyChange}
      />
      {!isSaaSMode && (
        <PermissionGuard
          permissions={["bb.settings.setWorkspaceProfile"]}
          display="block"
        >
          <TaskRunLogSection
            ref={taskRunLogRef}
            allowEdit={canEditProfile}
            onDirtyChange={onDirtyChange}
          />
        </PermissionGuard>
      )}
      {!isSaaSMode && (
        <PermissionGuard
          permissions={["bb.settings.setWorkspaceProfile"]}
          display="block"
        >
          <ProductImprovementSection
            ref={productImprovementRef}
            allowEdit={canEditProfile}
            onDirtyChange={onDirtyChange}
          />
        </PermissionGuard>
      )}
      {!isSaaSMode && (
        <PermissionGuard
          permissions={["bb.settings.setWorkspaceProfile"]}
          display="block"
        >
          <AuditLogSection
            ref={auditLogRef}
            allowEdit={canEditProfile}
            onDirtyChange={onDirtyChange}
          />
        </PermissionGuard>
      )}

      {isSaaSMode && <DangerZoneSection />}

      {feedback && (
        <div ref={message} className="z-10 bg-background py-2">
          <Alert variant={feedback.failed.length ? "error" : "warning"}>
            {feedback.partial && (
              <p>{t("settings.general.workspace.config-partly-updated")}</p>
            )}
            {feedback.failed.map(({ name, detail }) => (
              <p key={name} className="wrap-anywhere">
                {t("settings.general.workspace.failed-to-update-setting", {
                  title: name,
                })}
                {detail && `: ${detail}`}
              </p>
            ))}
            {feedback.uncertain.length > 0 && (
              <p>
                {t("settings.general.workspace.save-unconfirmed", {
                  title: feedback.uncertain.join(", "),
                })}
              </p>
            )}
            {feedback.restart && (
              <p>{t("settings.general.workspace.log-replica-restart")}</p>
            )}
          </Alert>
        </div>
      )}
      {(isDirty || saving) && (
        <StickyActionFooter
          ref={footer}
          contentPadding={false}
          left={
            <Button
              appearance="outline"
              disabled={saving}
              onClick={handleRevert}
            >
              {t("common.cancel")}
            </Button>
          }
          right={
            <Button disabled={saving} onClick={handleUpdate}>
              {t("common.update")}
            </Button>
          }
        />
      )}
    </WorkspacePageLayout>
  );
}
