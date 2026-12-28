import {
  type ComponentProps,
  forwardRef,
  useCallback,
  useEffect,
  useId,
  useImperativeHandle,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { CopyButton } from "@/components/ui/copy-button";
import { FormError, FormField, FormLabel } from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import { cn } from "@/lib/utils";
import type { ValidatedMessage } from "@/types";
import { randomString } from "@/utils";

const VALID_CHARS = "abcdefghijklmnopqrstuvwxyz1234567890-";
const RESOURCE_ID_PATTERN = /^[a-z]([a-z0-9-]{0,61}[a-z0-9])?$/;

export interface ResourceIdFieldRef {
  resourceId: string;
  isValidated: boolean;
  addValidationError: (message: string, options?: { focus?: boolean }) => void;
}

interface ResourceIdFieldProps {
  value: string;
  // Localized resource-type label (e.g. "Project", "Environment").
  // Used in the field label, description, placeholder, and validation
  // messages — NOT the user-entered title/name of the resource.
  resourceName: string;
  resourceTitle?: string;
  autoComplete?: ComponentProps<"input">["autoComplete"];
  suffix?: boolean;
  readonly?: boolean;
  // Keep the value the field is mounted with until the title changes, for a
  // caller that mounts it again with an ID the user has already settled on.
  keepInitialValue?: boolean;
  validate?: (resourceId: string) => Promise<ValidatedMessage[]>;
  onChange?: (value: string) => void;
  // Allow a draft owner to distinguish generated defaults from manual edits.
  onGenerated?: (value: string) => void;
  onValidationChange?: (isValid: boolean) => void;
}

function randomCharacter(ch?: string): string {
  const letters = "abcdefghijklmnopqrstuvwxyz";
  const index = ch
    ? ch.charCodeAt(0) % letters.length
    : Math.floor(Math.random() * letters.length);
  return letters.charAt(index);
}

function escapeTitle(str: string): string {
  return str
    .toLowerCase()
    .split("")
    .map((char) => {
      if (char === " ") return "-";
      if (char.match(/\s/)) return "";
      if (VALID_CHARS.includes(char)) return char;
      return randomCharacter(char);
    })
    .join("");
}

export const ResourceIdField = forwardRef<
  ResourceIdFieldRef,
  ResourceIdFieldProps
>(function ResourceIdField(
  {
    value,
    resourceName,
    resourceTitle,
    autoComplete,
    suffix = false,
    readonly = false,
    keepInitialValue = false,
    validate,
    onChange,
    onGenerated,
    onValidationChange,
  },
  ref
) {
  const { t } = useTranslation();
  const id = useId();
  const fieldRef = useRef<HTMLDivElement>(null);
  const [manualEdit, setManualEdit] = useState(false);
  const [messages, setMessages] = useState<ValidatedMessage[]>([]);
  const randomSuffixRef = useRef(randomString(4).toLowerCase());
  const initializedRef = useRef(false);
  const keptRef = useRef(
    keepInitialValue && value ? { value, title: resourceTitle } : undefined
  );
  // Use refs for callbacks to avoid re-triggering the auto-generate effect
  const generateRef = useRef(onGenerated ?? onChange);
  generateRef.current = onGenerated ?? onChange;
  const validateRef = useRef(validate);
  validateRef.current = validate;
  const onValidationChangeRef = useRef(onValidationChange);
  onValidationChangeRef.current = onValidationChange;

  const updateMessages = useCallback((msgs: ValidatedMessage[]) => {
    setMessages(msgs);
    onValidationChangeRef.current?.(msgs.length === 0);
  }, []);

  const validateId = useCallback(
    async (id: string): Promise<ValidatedMessage[]> => {
      const result: ValidatedMessage[] = [];

      if (id === "") {
        result.push({
          type: "error",
          message: t("resource-id.validation.empty", {
            resource: resourceName,
          }),
        });
      } else if (id.length > 64) {
        result.push({
          type: "error",
          message: t("resource-id.validation.overflow", {
            resource: resourceName,
          }),
        });
      } else if (!RESOURCE_ID_PATTERN.test(id)) {
        result.push({
          type: "error",
          message: t("resource-id.validation.pattern", {
            resource: resourceName,
          }),
        });
      }

      if (validateRef.current && result.length === 0) {
        const custom = await validateRef.current(id);
        if (Array.isArray(custom)) {
          result.push(...custom);
        }
      }

      return result;
    },
    [resourceName, t]
  );

  // Auto-generate from title
  useEffect(() => {
    if (readonly || manualEdit) return;
    if (keptRef.current && keptRef.current.title === resourceTitle) {
      validateId(keptRef.current.value).then(updateMessages);
      initializedRef.current = true;
      return;
    }
    keptRef.current = undefined;

    const parts: string[] = [];
    if (resourceTitle) {
      const escaped = escapeTitle(resourceTitle);
      if (suffix) {
        parts.push(escaped, randomSuffixRef.current);
      } else if (escaped) {
        parts.push(escaped);
      } else {
        parts.push(randomString(4).toLowerCase());
      }
    }
    const name = parts.join("-");

    generateRef.current?.(name);
    validateId(name).then((msgs) => {
      if (name && !initializedRef.current && msgs.length > 0) {
        const fallback = name + "-" + randomString(4).toLowerCase();
        generateRef.current?.(fallback);
        validateId(fallback).then(updateMessages);
      } else {
        updateMessages(msgs);
      }
      initializedRef.current = true;
    });
  }, [resourceTitle, readonly, manualEdit, suffix, validateId, updateMessages]);

  const handleManualInput = (newValue: string) => {
    onChange?.(newValue);
    setMessages([]);
    validateId(newValue).then(updateMessages);
  };

  // The same render that shows a server error may also unlock an inert form.
  const focusOnError = useRef(false);
  useLayoutEffect(() => {
    if (!focusOnError.current) return;
    focusOnError.current = false;
    if (!messages.length) return;
    fieldRef.current?.scrollIntoView({ block: "center" });
    fieldRef.current
      ?.querySelector<HTMLElement>("input, button")
      ?.focus({ preventScroll: true });
  }, [messages]);

  useImperativeHandle(
    ref,
    () => ({
      get resourceId() {
        return value;
      },
      get isValidated() {
        return messages.length === 0;
      },
      addValidationError(message: string, options) {
        const newMessages: ValidatedMessage[] = [
          ...messages,
          { type: "error", message },
        ];
        focusOnError.current = !!options?.focus;
        setMessages(newMessages);
        onValidationChangeRef.current?.(false);
      },
    }),
    [value, messages]
  );

  const invalid = messages.some((message) => message.type === "error");
  const editing = manualEdit && !readonly;
  const showMessages =
    messages.length > 0 &&
    (editing ||
      !!value ||
      resourceTitle === undefined ||
      !!resourceTitle.trim());
  const visible = readonly ? !!value : true;
  if (!visible) return null;

  return (
    <FormField
      ref={fieldRef}
      layout="vertical"
      title={
        editing ? (
          <FormLabel htmlFor={id}>
            {t("resource-id.self", { resource: resourceName })}
            <span aria-hidden="true" className="ml-0.5 text-error">
              *
            </span>
          </FormLabel>
        ) : undefined
      }
      description={
        editing ? (
          <span id={`${id}-hint`}>
            {t("resource-id.description", { resource: resourceName })}
          </span>
        ) : undefined
      }
    >
      {!editing ? (
        <div className="textinfolabel text-sm flex flex-wrap items-baseline gap-x-2">
          <div
            className={cn(
              "flex min-w-0 gap-x-2",
              readonly ? "items-center" : "items-baseline"
            )}
          >
            <span className="min-w-0 wrap-anywhere">
              {value ? (
                <>
                  {t("resource-id.self", { resource: resourceName })}:{" "}
                  <span className="text-control font-medium">{value}</span>
                </>
              ) : (
                t("resource-id.generation-hint", { resource: resourceName })
              )}
            </span>
            {readonly ? (
              <CopyButton
                content={value}
                label={t("common.copy-resource-id")}
              />
            ) : (
              <Button
                type="button"
                appearance="link"
                size="lg"
                className="h-auto shrink-0 p-0"
                onClick={() => setManualEdit(true)}
              >
                {value ? t("common.edit") : t("resource-id.set-manually")}
              </Button>
            )}
          </div>
          {!readonly && value && (
            <span className="text-xs wrap-anywhere">
              {t("resource-id.cannot-be-changed-later")}
            </span>
          )}
        </div>
      ) : (
        <Input
          id={id}
          required
          aria-invalid={invalid || undefined}
          aria-describedby={
            showMessages ? `${id}-hint ${id}-messages` : `${id}-hint`
          }
          value={value}
          autoComplete={autoComplete}
          onChange={(e) => handleManualInput(e.target.value)}
        />
      )}
      {showMessages && (
        <div id={`${id}-messages`}>
          {messages.map((msg) =>
            msg.type === "error" ? (
              <FormError key={msg.message}>{msg.message}</FormError>
            ) : (
              <p
                key={msg.message}
                className="text-xs text-warning wrap-anywhere"
              >
                {msg.message}
              </p>
            )
          )}
        </div>
      )}
    </FormField>
  );
});
