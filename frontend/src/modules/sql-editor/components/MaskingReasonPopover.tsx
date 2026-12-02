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
import { useCatalogTags } from "@/hooks/useCatalogTags";
import { getLevelLabel } from "@/lib/sensitive-data/catalogTags";
import {
  type MaskingAlgorithmKind,
  maskingAlgorithmTitleKey,
} from "@/lib/sensitive-data/maskingAlgorithm";
import { useSQLEditorEditorState } from "@/modules/sql-editor/store/editor";
import { useAppStore } from "@/stores/app";
import type { MaskingReason } from "@/types/proto-es/v1/sql_service_pb";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import { AccessGrantRequestDrawer } from "./AccessGrantRequestDrawer";

// The algorithm names the server reports in MaskingReason.algorithm.
const ALGORITHM_KIND_BY_NAME: Record<string, MaskingAlgorithmKind> = {
  "Full mask": "full-mask",
  "Range mask": "range-mask",
  "Hash (SHA-256)": "sha256-mask",
  "Inner/Outer mask": "inner-outer-mask",
  "Partial mask": "default-partial-mask",
  Reveal: "reveal",
};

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

  const { levels } = useCatalogTags();

  const formatAlgorithm = (algorithm: string): string => {
    const kind = ALGORITHM_KIND_BY_NAME[algorithm];
    return kind ? t(maskingAlgorithmTitleKey(kind)) : algorithm;
  };

  const handleTriggerClick = (event: SyntheticEvent) => {
    event.stopPropagation();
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
          render={
            <Button
              type="button"
              appearance="secondary"
              size="xs"
              aria-label={t("masking.reason.title")}
              className="relative h-auto gap-1 px-0 text-control-light hover:bg-transparent hover:text-control before:absolute before:-inset-1.5"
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
            </Button>
          }
        />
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
                <span className="text-control-light">
                  {t("masking.reason.semantic-type")}:
                </span>
                <span className="ml-1">{reason.semanticTypeTitle}</span>
              </div>
            )}

            {reason.algorithm && (
              <div className="text-sm">
                <span className="text-control-light">
                  {t("masking.reason.algorithm")}:
                </span>
                <span className="ml-1">
                  {formatAlgorithm(reason.algorithm)}
                </span>
              </div>
            )}

            {reason.context && (
              <div className="text-sm">
                <span className="text-control-light">
                  {t("masking.reason.context")}:
                </span>
                <span className="ml-1 wrap-anywhere">{reason.context}</span>
              </div>
            )}

            {reason.level > 0 && (
              <div className="text-sm">
                <span className="text-control-light">
                  {t("masking.reason.level")}:
                </span>
                <span className="ml-1">
                  {getLevelLabel(levels, reason.level)}
                </span>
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
