import { useId, useState } from "react";
import { useTranslation } from "react-i18next";
import { FormError, FormField, FormLabel } from "@/components/ui/form";
import { Textarea } from "@/components/ui/textarea";

export function AccessReasonField({
  required,
  readOnly = false,
  value,
  onChange,
}: {
  required: boolean;
  readOnly?: boolean;
  value: string;
  onChange: (reason: string) => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const [touched, setTouched] = useState(false);
  const invalid = required && touched && !value.trim();

  return (
    <FormField
      title={
        <FormLabel htmlFor={id}>
          {t("common.reason")}
          {required && !readOnly && (
            <span aria-hidden="true" className="text-error ml-0.5">
              *
            </span>
          )}
        </FormLabel>
      }
      description={
        <span id={`${id}-hint`}>{t("common.access-reason-hint")}</span>
      }
    >
      <Textarea
        id={id}
        usage="reason"
        readOnly={readOnly}
        required={required && !readOnly}
        value={value}
        onBlur={() => setTouched(true)}
        onChange={(event) => onChange(event.target.value)}
        aria-invalid={invalid || undefined}
        aria-describedby={invalid ? `${id}-hint ${id}-error` : `${id}-hint`}
      />
      {invalid && (
        <FormError id={`${id}-error`}>
          {t("common.access-reason-required")}
        </FormError>
      )}
    </FormField>
  );
}
