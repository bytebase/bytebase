import { useId } from "react";
import { useTranslation } from "react-i18next";
import {
  FormCharacterCount,
  FormError,
  FormField,
  FormFieldFeedback,
  FormLabel,
} from "@/components/ui/form";
import { Textarea } from "@/components/ui/textarea";

const limit = 1000;

export function TaskSkipReasonField({
  required = false,
  value,
  onChange,
}: {
  required?: boolean;
  value: string;
  onChange: (value: string) => void;
}) {
  const id = useId();
  const { t } = useTranslation();
  const invalid = required && !value.trim();

  return (
    <FormField data-testid="skip-reason-field">
      <FormLabel htmlFor={id}>
        {t("common.reason")}
        {required && (
          <span aria-hidden="true" className="text-error">
            {" "}
            *
          </span>
        )}
      </FormLabel>
      <Textarea
        id={id}
        usage="reason"
        required={required}
        aria-invalid={invalid || undefined}
        aria-describedby={invalid ? `${id}-error ${id}-count` : `${id}-count`}
        maxLength={limit}
        onChange={(event) => onChange(event.target.value)}
        value={value}
      />
      <FormFieldFeedback>
        {invalid && (
          <FormError id={`${id}-error`}>
            {t("task.skip-reason-required")}
          </FormError>
        )}
        <FormCharacterCount id={`${id}-count`} value={value} limit={limit} />
      </FormFieldFeedback>
    </FormField>
  );
}
