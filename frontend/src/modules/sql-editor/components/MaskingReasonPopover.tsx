import { EyeOff } from "lucide-react";
import type { SyntheticEvent } from "react";
import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover";
import { useAppProject } from "@/hooks/useAppProject";
import { useSQLEditorEditorState } from "@/modules/sql-editor/store/editor";
import { useAppStore } from "@/stores/app";
import type { MaskingReason } from "@/types/proto-es/v1/sql_service_pb";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import { AccessGrantRequestDrawer } from "./AccessGrantRequestDrawer";

interface Props {
  readonly reason: MaskingReason;
  readonly statement?: string;
  readonly database?: string;
  readonly onClick?: () => void;
}

export function MaskingReasonPopover({
  reason,
  statement,
  database,
  onClick,
}: Props) {
  const { t } = useTranslation();
  const [showDrawer, setShowDrawer] = useState(false);

  const projectName = useSQLEditorEditorState((s) => s.project);
  const project = useAppProject(projectName);
  const hasJITFeatureFlag = useAppStore((s) =>
    s.hasFeature(PlanFeature.FEATURE_JIT)
  );

  const hasJITFeature = useMemo(
    () => !!project?.allowJustInTimeAccess && hasJITFeatureFlag,
    [project, hasJITFeatureFlag]
  );

  const targets = useMemo(() => (database ? [database] : []), [database]);

  const formatAlgorithm = (algorithm: string): string => {
    const normalized = algorithm.trim().toLowerCase();
    switch (normalized) {
      case "full mask":
        return t("masking.algorithms.full-mask");
      case "partial mask":
        return t("masking.algorithms.partial-mask");
      case "inner/outer mask":
        return t("masking.algorithms.inner-outer-mask");
      case "hash (md5)":
        return t("masking.algorithms.hash-md5");
      case "hash (sha-256)":
        return t("masking.algorithms.hash-sha256");
      default: {
        const key = `masking.algorithms.${normalized.replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "")}`;
        const translated = t(key);
        return translated === key ? algorithm : translated;
      }
    }
  };

  const handleTriggerClick = (event: SyntheticEvent) => {
    stopResultTableEvent(event);
    onClick?.();
  };

  const stopResultTableEvent = (event: SyntheticEvent) => {
    event.stopPropagation();
  };

  return (
    <>
      <Popover>
        <PopoverTrigger
          openOnHover
          delay={100}
          aria-label={t("masking.reason.title")}
          className="relative inline-flex cursor-pointer items-center gap-1 rounded-xs text-control-placeholder transition-colors hover:text-control focus:outline-hidden focus-visible:ring-2 focus-visible:ring-accent after:absolute after:-inset-2 after:content-['']"
          onClick={handleTriggerClick}
          onPointerDown={stopResultTableEvent}
        >
          {reason.semanticTypeIcon && (
            <img
              src={reason.semanticTypeIcon}
              className="size-3 object-contain"
              alt=""
            />
          )}
          <EyeOff className="size-3" />
        </PopoverTrigger>
        <PopoverContent
          side="bottom"
          align="start"
          className="min-w-80 max-w-md"
          onClick={stopResultTableEvent}
          onPointerDown={stopResultTableEvent}
        >
          <div className="w-full flex flex-col gap-y-2">
            <div className="font-medium flex items-center gap-2">
              {reason.semanticTypeIcon && (
                <img
                  src={reason.semanticTypeIcon}
                  className="size-4 object-contain"
                  alt=""
                />
              )}
              {t("masking.reason.title")}
            </div>

            {reason.semanticTypeTitle && (
              <div className="text-sm">
                <span className="text-control-placeholder">
                  {t("masking.reason.semantic-type")}:
                </span>
                <span className="ml-1">{reason.semanticTypeTitle}</span>
              </div>
            )}

            {reason.algorithm && (
              <div className="text-sm">
                <span className="text-control-placeholder">
                  {t("masking.reason.algorithm")}:
                </span>
                <span className="ml-1">
                  {formatAlgorithm(reason.algorithm)}
                </span>
              </div>
            )}

            {reason.context && (
              <div className="text-sm">
                <span className="text-control-placeholder">
                  {t("masking.reason.context")}:
                </span>
                <span className="ml-1 wrap-anywhere">{reason.context}</span>
              </div>
            )}

            {!!reason.classificationLevel && (
              <div className="text-sm">
                <span className="text-control-placeholder">
                  {t("masking.reason.classification")}:
                </span>
                <span className="ml-1">{reason.classificationLevel}</span>
              </div>
            )}

            {hasJITFeature && statement && (
              <Button
                size="sm"
                variant="default"
                className="self-start"
                onClick={() => setShowDrawer(true)}
              >
                {t("sql-editor.request-unmask")}
              </Button>
            )}
          </div>
        </PopoverContent>
      </Popover>

      {showDrawer && (
        <AccessGrantRequestDrawer
          query={statement}
          targets={targets}
          unmask={true}
          onClose={() => setShowDrawer(false)}
        />
      )}
    </>
  );
}
