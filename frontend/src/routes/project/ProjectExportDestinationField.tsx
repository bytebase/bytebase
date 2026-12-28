import { X } from "lucide-react";
import { useRef } from "react";
import { useTranslation } from "react-i18next";
import { FeatureBadge } from "@/components/FeatureBadge";
import { LearnMoreLink } from "@/components/LearnMoreLink";
import {
  FormControlGroup,
  FormControlRow,
  FormError,
  FormField,
  FormLabel,
} from "@/components/ui/form";
import { IconButton } from "@/components/ui/icon-button";
import { Input } from "@/components/ui/input";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";

interface Props {
  value: string;
  onChange: (value: string) => void;
  disabled: boolean;
  // Clearing needs no license, so it stays available after a license lapses.
  canClear: boolean;
  error?: string;
  announceError?: boolean;
}

// One row per destination provider, so another provider adds a row.
export function ProjectExportDestinationField({
  value,
  onChange,
  disabled,
  canClear,
  error,
  announceError = true,
}: Props) {
  const { t } = useTranslation();

  return (
    <FormField
      title={
        <span className="flex items-center gap-x-2">
          {t("project.settings.export-destination.self")}
          <FeatureBadge feature={PlanFeature.FEATURE_SHAREPOINT_EXPORT} />
        </span>
      }
      description={
        <>
          {t("project.settings.export-destination.description")}{" "}
          <LearnMoreLink href="https://docs.bytebase.com/security/database-permission/export/sharepoint?source=console" />
        </>
      }
    >
      <FormControlGroup>
        <DestinationRow
          id="project-export-destination-sharepoint"
          label={t("export-data.destination.sharepoint")}
          placeholder={t(
            "project.settings.export-destination.sharepoint-placeholder"
          )}
          value={value}
          onChange={onChange}
          disabled={disabled}
          canClear={canClear}
          invalid={!!error}
        />
      </FormControlGroup>
      {error && (
        <FormError
          role={announceError ? "alert" : "note"}
          id="project-export-destination-error"
        >
          {error}
        </FormError>
      )}
    </FormField>
  );
}

function DestinationRow({
  id,
  label,
  placeholder,
  value,
  onChange,
  disabled,
  canClear,
  invalid,
}: {
  id: string;
  label: string;
  placeholder: string;
  value: string;
  onChange: (value: string) => void;
  disabled: boolean;
  canClear: boolean;
  invalid: boolean;
}) {
  const { t } = useTranslation();
  const inputRef = useRef<HTMLInputElement>(null);
  const showClear = canClear && value !== "";

  return (
    <FormControlRow className="w-full max-w-2xl">
      <FormLabel htmlFor={id} className="w-24 shrink-0">
        {label}
      </FormLabel>
      <div className="relative min-w-0 flex-1">
        <Input
          ref={inputRef}
          id={id}
          type="url"
          className={showClear ? "pr-10!" : undefined}
          value={value}
          disabled={disabled}
          aria-invalid={invalid}
          aria-describedby={
            invalid ? "project-export-destination-error" : undefined
          }
          placeholder={placeholder}
          onChange={(event) => onChange(event.target.value)}
        />
        {showClear && (
          <IconButton
            icon={X}
            type="button"
            size="md"
            className="absolute right-0 top-0"
            aria-label={t("common.clear")}
            title={t("common.clear")}
            onClick={() => {
              onChange("");
              inputRef.current?.focus();
            }}
          />
        )}
      </div>
    </FormControlRow>
  );
}
