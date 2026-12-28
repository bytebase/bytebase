import { Plus, Trash2 } from "lucide-react";
import {
  type Ref,
  useEffect,
  useId,
  useImperativeHandle,
  useMemo,
  useState,
} from "react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { MAX_LABEL_VALUE_LENGTH } from "@/utils";

export interface LabelListEditorItem {
  key: string;
  value: string;
  message?: string;
  allowEmpty?: boolean;
}

export interface LabelListEditorFlattenedError {
  key: string;
  errors: string[];
}

export type LabelEditorControl =
  | { kind: "key" | "value" | "remove"; row: number }
  | { kind: "add" };

export interface LabelListEditorHandle {
  validate: () => boolean;
}

export interface LabelListEditorProps {
  ref?: Ref<LabelListEditorHandle>;
  controlRef?: (
    control: LabelEditorControl,
    element: HTMLInputElement | HTMLButtonElement | null
  ) => void;
  kvList: LabelListEditorItem[];
  onChange: (list: LabelListEditorItem[]) => void;
  readonly: boolean;
  showErrors?: boolean;
  validateProjectLabels?: boolean;
  onErrorsChange?: (errors: string[]) => void;
}

export function LabelListEditor({
  ref,
  controlRef,
  kvList,
  onChange,
  readonly,
  showErrors = true,
  validateProjectLabels = false,
  onErrorsChange,
}: LabelListEditorProps) {
  const { t } = useTranslation();
  const id = useId();
  const [touched, setTouched] = useState<{ key?: boolean; value?: boolean }[]>(
    []
  );
  const touch = (index: number, field: "key" | "value") => {
    if (!validateProjectLabels) return;
    setTouched((previous) => {
      const next = previous.slice();
      next[index] = { ...next[index], [field]: true };
      return next;
    });
  };
  const rowRefs = useMemo(
    () =>
      controlRef &&
      Array.from({ length: kvList.length }, (_, row) => ({
        key: (element: HTMLInputElement | null) =>
          controlRef({ kind: "key", row }, element),
        value: (element: HTMLInputElement | null) =>
          controlRef({ kind: "value", row }, element),
        remove: (element: HTMLButtonElement | null) =>
          controlRef({ kind: "remove", row }, element),
      })),
    [controlRef, kvList.length]
  );
  const addRef = useMemo(
    () =>
      controlRef &&
      ((element: HTMLButtonElement | null) =>
        controlRef({ kind: "add" }, element)),
    [controlRef]
  );

  const errorList = useMemo(() => {
    return kvList.map((kv) => {
      const errors = { key: [] as string[], value: [] as string[] };
      if (!kv.key) {
        errors.key.push(t("label.error.key-necessary"));
      } else if (
        validateProjectLabels &&
        !/^[a-z][a-z0-9_-]{0,62}$/.test(kv.key)
      ) {
        errors.key.push(t("label.error.key-format"));
      } else if (kvList.filter((item) => item.key === kv.key).length > 1) {
        errors.key.push(t("label.error.key-duplicated"));
      }
      if (!kv.value) {
        if (kv.allowEmpty || validateProjectLabels) {
          return errors;
        }
        errors.value.push(t("label.error.value-necessary"));
      } else if (kv.value.length > MAX_LABEL_VALUE_LENGTH) {
        errors.value.push(
          t("label.error.max-value-length-exceeded", {
            length: MAX_LABEL_VALUE_LENGTH,
          })
        );
      } else if (validateProjectLabels && !/^[a-zA-Z0-9_-]+$/.test(kv.value)) {
        errors.value.push(t("label.error.value-format"));
      }
      return errors;
    });
  }, [kvList, t, validateProjectLabels]);

  const visibleErrorList = useMemo(
    () =>
      showErrors
        ? errorList
        : kvList.map(() => ({ key: [] as string[], value: [] as string[] })),
    [errorList, kvList, showErrors]
  );

  const flattenedErrors = useMemo(() => {
    return kvList.reduce<LabelListEditorFlattenedError[]>((list, kv, index) => {
      const errors = visibleErrorList[index] ?? { key: [], value: [] };
      const combinedErrors = [...errors.key, ...errors.value];
      if (combinedErrors.length > 0) {
        list.push({
          key: kv.key,
          errors: combinedErrors,
        });
      }
      return list;
    }, []);
  }, [kvList, visibleErrorList]);

  const flatErrors = useMemo(() => {
    return flattenedErrors.flatMap((item) => item.errors);
  }, [flattenedErrors]);

  useEffect(() => {
    onErrorsChange?.(flatErrors);
  }, [flatErrors, flattenedErrors, onErrorsChange]);

  useImperativeHandle(
    ref,
    () => ({
      validate() {
        if (readonly || !flatErrors.length) return true;
        setTouched(
          errorList.map(({ key, value }) => ({
            key: key.length > 0,
            value: value.length > 0,
          }))
        );
        return false;
      },
    }),
    [readonly, flatErrors, errorList]
  );

  const allowAddLabel =
    flatErrors.length === 0 && (!validateProjectLabels || kvList.length < 64);

  const updateKey = (index: number, key: string) => {
    onChange(kvList.map((kv, i) => (i === index ? { ...kv, key } : kv)));
  };

  const updateValue = (index: number, value: string) => {
    onChange(kvList.map((kv, i) => (i === index ? { ...kv, value } : kv)));
  };

  const handleRemove = (index: number) => {
    if (validateProjectLabels) {
      setTouched((previous) => [
        ...previous.slice(0, index),
        ...previous.slice(index + 1),
      ]);
    }
    onChange(kvList.filter((_, i) => i !== index));
  };

  const handleAdd = () => {
    if (validateProjectLabels) {
      setTouched((previous) => previous.slice(0, kvList.length));
    }
    onChange([...kvList, { key: "", value: "" }]);
  };

  return (
    <div className="flex flex-col gap-y-2">
      <div className="flex flex-wrap gap-x-2 gap-y-2">
        {kvList.map((kv, index) => {
          const errors = visibleErrorList[index] ?? { key: [], value: [] };
          const showKey = !validateProjectLabels || touched[index]?.key;
          const showValue = !validateProjectLabels || touched[index]?.value;
          const keyError = showKey && errors.key[0];
          const valueError = showValue && errors.value[0];
          const errorId = id + "-error-" + index;

          return (
            <div
              key={index}
              className="flex min-w-0 max-w-full flex-col gap-y-1"
            >
              <div className="text-sm flex gap-x-2">
                <div className="flex min-w-0 flex-col">
                  <span className="mb-1 text-xs font-medium">
                    {t("common.key")} {index + 1}
                  </span>
                  {readonly ? (
                    <span className="flex h-8 items-center">{kv.key}</span>
                  ) : (
                    <Input
                      ref={rowRefs?.[index].key}
                      value={kv.key}
                      placeholder={t("setting.label.key-placeholder")}
                      aria-label={t("common.key") + " " + (index + 1)}
                      onBlur={() => touch(index, "key")}
                      aria-describedby={keyError ? errorId + "-key" : undefined}
                      aria-invalid={
                        (showKey && errors.key.length > 0) || undefined
                      }
                      onChange={(event) => updateKey(index, event.target.value)}
                    />
                  )}
                </div>
                <div className="flex min-w-0 flex-col">
                  <span className="mb-1 text-xs font-medium">
                    {t("common.value")} {index + 1}
                  </span>
                  <div className="flex items-center gap-x-2">
                    {readonly ? (
                      <span className="flex h-8 items-center">
                        {kv.value || (
                          <span className="text-control-placeholder">
                            {t("label.empty-label-value")}
                          </span>
                        )}
                      </span>
                    ) : (
                      <Input
                        ref={rowRefs?.[index].value}
                        value={kv.value}
                        placeholder={t("setting.label.value-placeholder")}
                        aria-label={t("common.value") + " " + (index + 1)}
                        onBlur={() => touch(index, "value")}
                        aria-describedby={
                          valueError ? errorId + "-value" : undefined
                        }
                        aria-invalid={
                          (showValue && errors.value.length > 0) || undefined
                        }
                        onChange={(event) =>
                          updateValue(index, event.target.value)
                        }
                      />
                    )}
                    <Button
                      ref={rowRefs?.[index].remove}
                      type="button"
                      appearance="secondary"
                      size="xs"
                      aria-label={t("common.delete")}
                      className={`ml-1 ${readonly ? "invisible" : "visible"} text-control-light hover:text-error`}
                      onClick={() => handleRemove(index)}
                    >
                      <Trash2 className="w-4 h-4" />
                    </Button>
                  </div>
                  {kv.message && (
                    <div className="textinfolabel">{kv.message}</div>
                  )}
                </div>
              </div>
              {(keyError || valueError) && (
                <ul className="list-disc list-outside pl-4 text-xs text-error">
                  {keyError && <li id={errorId + "-key"}>{keyError}</li>}
                  {valueError && <li id={errorId + "-value"}>{valueError}</li>}
                </ul>
              )}
            </div>
          );
        })}
      </div>
      <div>
        <Button
          ref={addRef}
          appearance="outline"
          size="sm"
          disabled={readonly || !allowAddLabel}
          onClick={handleAdd}
        >
          <Plus className="mr-1 h-4 w-4" />
          {t("label.add-label")}
        </Button>
      </div>
    </div>
  );
}
