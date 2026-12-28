import { create } from "@bufbuild/protobuf";
import {
  type ChangeEvent,
  type DragEvent,
  forwardRef,
  useCallback,
  useEffect,
  useImperativeHandle,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import { useTranslation } from "react-i18next";
import { FeatureBadge } from "@/components/FeatureBadge";
import {
  PermissionGuard,
  usePermissionCheck,
} from "@/components/PermissionGuard";
import { Button } from "@/components/ui/button";
import { CopyButton } from "@/components/ui/copy-button";
import {
  FormError,
  FormField,
  FormFieldGroup,
  FormSection,
} from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import { usePlanFeature, useWorkspace } from "@/hooks/useAppState";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import { WorkspaceSchema } from "@/types/proto-es/v1/workspace_service_pb";
import type { SectionHandle } from "./useSettingSection";

const MAX_FILE_SIZE_MIB = 2;
const SUPPORT_IMAGE_EXTENSIONS = [".jpg", ".jpeg", ".png", ".webp", ".svg"];

interface BrandingSectionProps {
  title: string;
  onDirtyChange: () => void;
}

const convertFileToBase64 = (file: File): Promise<string> =>
  new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.readAsDataURL(file);
    reader.onload = () => resolve(reader.result as string);
    reader.onerror = (error) => reject(error);
  });

export const BrandingSection = forwardRef<SectionHandle, BrandingSectionProps>(
  function BrandingSection({ title, onDirtyChange }, ref) {
    const { t } = useTranslation();
    const workspace = useWorkspace();
    const updateWorkspace = useAppStore((state) => state.updateWorkspace);
    const hasBrandingFeature = usePlanFeature(PlanFeature.FEATURE_CUSTOM_LOGO);

    const [canEdit] = usePermissionCheck(["bb.workspaces.update"]);

    const [localTitle, setLocalTitle] = useState(workspace?.title ?? "");
    const [touched, setTouched] = useState(false);
    const invalid = canEdit && !!workspace && !localTitle.trim();
    const [logoUrl, setLogoUrl] = useState(workspace?.logo ?? "");
    const [loading, setLoading] = useState(false);
    const [dropActive, setDropActive] = useState(false);

    const fileInputRef = useRef<HTMLInputElement>(null);

    const workspaceID = (workspace?.name ?? "").replace(/^workspaces\//, "");

    const isDirty = useCallback(() => {
      if (!workspace) return false;
      const titleChanged = localTitle.trim() !== workspace.title.trim();
      const logoChanged = logoUrl !== (workspace.logo ?? "");
      return titleChanged || logoChanged;
    }, [localTitle, logoUrl, workspace]);

    const revert = useCallback(() => {
      setTouched(false);
      setLocalTitle(workspace?.title ?? "");
      setLogoUrl(workspace?.logo ?? "");
    }, [workspace]);

    const update = useCallback(async () => {
      if (loading || !workspace || invalid) return;
      setLoading(true);
      try {
        const updateMasks: string[] = [];
        const ws = create(WorkspaceSchema, workspace);

        if (localTitle.trim() !== workspace.title.trim()) {
          ws.title = localTitle.trim();
          updateMasks.push("title");
        }
        if (logoUrl !== (workspace.logo ?? "")) {
          ws.logo = logoUrl;
          updateMasks.push("logo");
        }

        await updateWorkspace(ws, updateMasks, {
          byCaller: true,
          verify: true,
        });
      } finally {
        setLoading(false);
      }
    }, [loading, invalid, workspace, localTitle, logoUrl, updateWorkspace]);

    const loaded = useRef(workspace?.name);
    useEffect(() => {
      if (!workspace || loaded.current === workspace.name) return;
      loaded.current = workspace.name;
      revert();
    }, [workspace, revert]);
    useImperativeHandle(ref, () => ({
      isDirty,
      revert,
      update,
      isInvalid: () => invalid,
      revealErrors: () => setTouched(true),
    }));

    // Notify parent of dirty changes
    useLayoutEffect(() => {
      onDirtyChange();
    }, [localTitle, logoUrl, onDirtyChange]);

    const validateFile = useCallback(
      (file: File): boolean => {
        const extension = `.${file.name.toLowerCase().split(".").pop()}`;
        if (!SUPPORT_IMAGE_EXTENSIONS.includes(extension)) {
          pushNotification({
            module: "bytebase",
            style: "CRITICAL",
            title: t("common.file-selector.type-limit", {
              extension: SUPPORT_IMAGE_EXTENSIONS.join(", "),
            }),
          });
          return false;
        }
        if (file.size > MAX_FILE_SIZE_MIB * 1024 * 1024) {
          pushNotification({
            module: "bytebase",
            style: "CRITICAL",
            title: t("common.file-selector.size-limit", {
              size: MAX_FILE_SIZE_MIB,
            }),
          });
          return false;
        }
        return true;
      },
      [t]
    );

    const handleFileSelect = useCallback(
      async (file: File) => {
        if (!validateFile(file)) return;
        const base64 = await convertFileToBase64(file);
        setLogoUrl(base64);
      },
      [validateFile]
    );

    const handleFileInput = useCallback(
      (e: ChangeEvent<HTMLInputElement>) => {
        const file = e.target.files?.[0];
        if (file) handleFileSelect(file);
        if (fileInputRef.current) fileInputRef.current.value = "";
      },
      [handleFileSelect]
    );

    const handleDrop = useCallback(
      (e: DragEvent<HTMLDivElement>) => {
        e.preventDefault();
        setDropActive(false);
        if (!canEdit || !hasBrandingFeature) return;
        const file = e.dataTransfer?.files?.[0];
        if (file) handleFileSelect(file);
      },
      [canEdit, hasBrandingFeature, handleFileSelect]
    );

    const uploadDisabled = !canEdit || !hasBrandingFeature;

    return (
      <FormSection id="branding" title={title}>
        <PermissionGuard permissions={["bb.workspaces.update"]} display="block">
          <FormFieldGroup>
            {/* Workspace ID */}
            <FormField title={t("settings.general.workspace.id")}>
              <div className="flex items-center gap-2">
                <Input
                  className="min-w-0 flex-1"
                  value={workspaceID}
                  aria-label={t("settings.general.workspace.id")}
                  readOnly
                />
                <CopyButton
                  content={workspaceID}
                  size="md"
                  appearance="outline"
                  label={t("common.copy-workspace-id")}
                />
              </div>
            </FormField>

            {/* Workspace Title */}
            <FormField
              title={
                <label htmlFor="workspace-title">
                  {t("settings.general.workspace.title")}
                  {canEdit && (
                    <span aria-hidden="true" className="text-error">
                      {" "}
                      *
                    </span>
                  )}
                </label>
              }
            >
              <Input
                id="workspace-title"
                required={canEdit}
                aria-invalid={invalid && touched}
                aria-describedby={
                  invalid && touched ? "workspace-title-error" : undefined
                }
                onBlur={() => setTouched(true)}
                value={localTitle}
                onChange={(e) => {
                  setLocalTitle(e.target.value);
                  if (e.target.value.trim()) setTouched(false);
                }}
                disabled={!canEdit}
              />
              {invalid && touched && (
                <FormError id="workspace-title-error">
                  {t("workspace-setup.workspace.workspace-name-required")}
                </FormError>
              )}
            </FormField>

            {/* Logo */}
            <FormField
              title={
                <span className="flex items-center gap-x-2">
                  {t("settings.general.workspace.logo")}
                  <FeatureBadge
                    feature={PlanFeature.FEATURE_CUSTOM_LOGO}
                    clickable
                  />
                </span>
              }
              description={t("settings.general.workspace.logo-aspect")}
            >
              <div>
                <div
                  className={`flex justify-center border-2 border-control-border border-dashed rounded-xs relative h-48 transition-all ${
                    dropActive ? "bg-control-bg-hover opacity-100" : ""
                  } ${uploadDisabled ? "cursor-not-allowed" : "cursor-pointer hover:bg-control-bg"}`}
                  onClick={() => {
                    if (!uploadDisabled) fileInputRef.current?.click();
                  }}
                  onDrop={handleDrop}
                  onDragOver={(e) => e.preventDefault()}
                  onDragEnter={() => setDropActive(true)}
                  onDragLeave={() => setDropActive(false)}
                >
                  {/* Logo preview */}
                  <div
                    className="w-full bg-no-repeat bg-contain bg-center rounded-sm pointer-events-none m-4"
                    style={{
                      backgroundImage: logoUrl ? `url(${logoUrl})` : undefined,
                    }}
                  />
                  {/* Upload overlay */}
                  <div
                    className={`flex flex-col gap-y-1 text-center justify-center items-center absolute top-0 bottom-0 left-0 right-0 ${
                      logoUrl
                        ? "opacity-0 hover:opacity-80 hover:bg-control-bg"
                        : ""
                    }`}
                  >
                    <div className="text-sm text-control inline-flex pointer-events-none">
                      <span className="relative cursor-pointer rounded-xs font-medium text-accent hover:text-main">
                        {t("settings.general.workspace.select-logo")}
                      </span>
                      <p className="pl-1">
                        {t("settings.general.workspace.drag-logo")}
                      </p>
                    </div>
                    <p className="text-xs text-control-light pointer-events-none">
                      {t("settings.general.workspace.logo-upload-tip", {
                        extension: SUPPORT_IMAGE_EXTENSIONS.join(", "),
                        size: MAX_FILE_SIZE_MIB,
                      })}
                    </p>
                  </div>
                  <Input
                    ref={fileInputRef}
                    type="file"
                    accept={SUPPORT_IMAGE_EXTENSIONS.join(",")}
                    className="sr-only hidden"
                    disabled={uploadDisabled}
                    onChange={handleFileInput}
                  />
                </div>
              </div>
              {logoUrl && (
                <div className="flex justify-end gap-x-3">
                  <Button
                    variant="destructive"
                    disabled={!canEdit}
                    onClick={() => setLogoUrl("")}
                  >
                    {t("common.delete")}
                  </Button>
                </div>
              )}
            </FormField>
          </FormFieldGroup>
        </PermissionGuard>
      </FormSection>
    );
  }
);
