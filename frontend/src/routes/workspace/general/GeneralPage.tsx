import { useCallback, useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { PermissionGuard } from "@/components/PermissionGuard";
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

  const handleRevert = useCallback(() => {
    for (const ref of allRefs) {
      ref.current?.revert();
    }
    setDirtyKey((k) => k + 1);
  }, []);

  const handleUpdate = useCallback(async () => {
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

    let failedCount = 0;
    let totalCount = 0;
    let logSaved = false;
    for (const { name, handle, isLog } of sections) {
      if (handle.isDirty()) {
        totalCount++;
        try {
          await handle.update();
          logSaved ||= !!isLog;
        } catch (e) {
          console.error(e);
          failedCount++;
          pushNotification({
            module: "bytebase",
            style: "WARN",
            title: t("settings.general.workspace.failed-to-update-setting", {
              title: name,
            }),
          });
        }
      }
    }
    if (totalCount > 0 && totalCount !== failedCount) {
      // Log settings apply only on the replica that served the update.
      const needRestart = logSaved && !!useAppStore.getState().subscription?.ha;
      pushNotification({
        module: "bytebase",
        style: failedCount === 0 ? "SUCCESS" : "WARN",
        title:
          failedCount === 0
            ? t("settings.general.workspace.config-updated")
            : t("settings.general.workspace.config-partly-updated"),
        description: needRestart
          ? t("settings.general.workspace.log-replica-restart")
          : undefined,
        manualHide: needRestart,
      });
    }
    setDirtyKey((k) => k + 1);
  }, [t]);

  // Route change guard — both browser close and in-app navigation
  useUnsavedChangesGuard(isDirty);

  // Hash scroll on mount
  useEffect(() => {
    if (location.hash) {
      document.body.querySelector(location.hash)?.scrollIntoView();
    }
  }, []);

  return (
    <WorkspacePageLayout className="py-0 divide-y divide-block-border">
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

      {isDirty && (
        <StickyActionFooter
          contentPadding={false}
          left={
            <Button appearance="outline" onClick={handleRevert}>
              {t("common.cancel")}
            </Button>
          }
          right={<Button onClick={handleUpdate}>{t("common.update")}</Button>}
        />
      )}
    </WorkspacePageLayout>
  );
}
