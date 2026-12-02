import { useTranslation } from "react-i18next";
import { LevelBadge } from "@/components/LevelBadge";
import { EllipsisText } from "@/components/ui/ellipsis-text";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import type { ControlSize } from "@/components/ui/styles.stylex";
import { Tooltip } from "@/components/ui/tooltip";
import { useCatalogTags } from "@/hooks/useCatalogTags";
import {
  type CatalogTags,
  getLevelLabel,
  getLevelTag,
  getStringTag,
  withLevelTag,
  withStringTag,
} from "@/lib/sensitive-data/catalogTags";
import { cn } from "@/lib/utils";
import { useAppStore } from "@/stores/app";
import type { CatalogTagSetting_CustomTag } from "@/types/proto-es/v1/setting_service_pb";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";

const NONE_VALUE = "__NONE__";

// Receives the target's tags as stored when the save runs, not as rendered, so
// concurrent edits to different tags compose instead of overwriting each other.
export type CatalogTagsUpdate = (current: CatalogTags) => CatalogTags;

interface TagControlProps {
  id?: string;
  tags: CatalogTags | undefined;
  readonly?: boolean;
  size?: ControlSize;
  className?: string;
  onChange: (update: CatalogTagsUpdate) => void | Promise<void>;
}

// Catalog tag editing is licensed per workspace (Enterprise), not per
// instance, so dev and staging catalogs can be tagged without instance seats.
export function useCatalogTagFeature(): boolean {
  return useAppStore((s) =>
    s.hasFeature(PlanFeature.FEATURE_DATA_CLASSIFICATION)
  );
}

function EmptyTagValue() {
  return <span className="text-control-placeholder">-</span>;
}

function TagSelect({
  id,
  ariaLabel,
  className,
  size = "sm",
  options,
  value,
  onValueChange,
}: {
  id?: string;
  ariaLabel: string;
  className?: string;
  size?: ControlSize;
  options: { label: string; value: string }[];
  value: string;
  onValueChange: (value: string) => void;
}) {
  const { t } = useTranslation();
  const noneLabel = t("database.catalog-tags.none");
  // Keep a value that is no longer defined visible instead of showing "None".
  const selectOptions =
    !value || options.some((option) => option.value === value)
      ? options
      : [...options, { label: value, value }];
  return (
    <Select
      value={value || NONE_VALUE}
      onValueChange={(next) =>
        onValueChange(!next || next === NONE_VALUE ? "" : String(next))
      }
    >
      <SelectTrigger
        id={id}
        size={size}
        aria-label={ariaLabel}
        className={cn("w-full min-w-28 max-w-56", className)}
        onClick={(event) => event.stopPropagation()}
      >
        <SelectValue className="min-w-0 flex-1 text-left">
          {(current: string | null) => {
            const label =
              !current || current === NONE_VALUE
                ? noneLabel
                : (selectOptions.find((option) => option.value === current)
                    ?.label ?? current);
            return <EllipsisText text={label} />;
          }}
        </SelectValue>
      </SelectTrigger>
      <SelectContent>
        <SelectItem value={NONE_VALUE}>{noneLabel}</SelectItem>
        {selectOptions.map((option) => (
          <SelectItem key={option.value} value={option.value}>
            {option.label}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

// Edits the bb.level attached to one catalog object. Read-only mode shows the
// attached level, or "-" when none is.
export function LevelTagSelect({
  id,
  tags,
  readonly,
  size,
  className,
  onChange,
}: TagControlProps) {
  const { t } = useTranslation();
  const { levels } = useCatalogTags();
  const level = getLevelTag(tags);
  if (readonly) {
    return level > 0 ? <LevelBadge level={level} /> : <EmptyTagValue />;
  }
  return (
    <TagSelect
      id={id}
      ariaLabel={t("database.catalog-tags.level")}
      className={className}
      size={size}
      value={level > 0 ? String(level) : ""}
      options={levels.map((item) => ({
        label: getLevelLabel(levels, item.level),
        value: String(item.level),
      }))}
      onValueChange={(value) => {
        const next = value ? Number(value) : 0;
        void onChange((current) => withLevelTag(current, next));
      }}
    />
  );
}

export function CustomTagSelect({
  id,
  tag,
  tags,
  readonly,
  size,
  className,
  onChange,
}: TagControlProps & { tag: CatalogTagSetting_CustomTag }) {
  const value = getStringTag(tags, tag.key);
  if (readonly) {
    return value ? (
      <EllipsisText
        text={value}
        className={cn("max-w-56 text-main", className)}
      />
    ) : (
      <EmptyTagValue />
    );
  }
  return (
    <TagSelect
      id={id}
      ariaLabel={tag.title || tag.key}
      className={className}
      size={size}
      value={value}
      options={tag.allowedValues.map((allowed) => ({
        label: allowed,
        value: allowed,
      }))}
      onValueChange={(next) =>
        void onChange((current) => withStringTag(current, tag.key, next))
      }
    />
  );
}

// Shows the effective level when containers raise it above the object's own.
export function EffectiveLevelHint({
  tags,
  effectiveLevel,
}: {
  tags: CatalogTags | undefined;
  effectiveLevel: number;
}) {
  const { t } = useTranslation();
  if (effectiveLevel <= getLevelTag(tags)) return null;
  return (
    <Tooltip
      content={t("database.catalog-tags.effective-level-description")}
      render={
        <span
          className="inline-flex shrink-0 items-center gap-1 rounded-xs focus-visible:outline-hidden focus-visible:ring-2 focus-visible:ring-accent"
          tabIndex={0}
        />
      }
    >
      <span className="text-xs text-control-light">
        {t("database.catalog-tags.effective-level")}
      </span>
      <LevelBadge level={effectiveLevel} />
    </Tooltip>
  );
}
