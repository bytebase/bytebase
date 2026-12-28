import { type ReactNode, useLayoutEffect, useReducer, useRef } from "react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { StickyActionFooter } from "@/components/ui/sticky-action-footer";

export function useSettingsValidation() {
  const formRef = useRef<HTMLFieldSetElement>(null);
  const [attempt, focusFirstError] = useReducer(
    (count: number) => count + 1,
    0
  );

  // Reveal all errors before locating the first editable control in page order.
  useLayoutEffect(() => {
    if (!attempt) return;
    const field = formRef.current?.querySelector<HTMLElement>(
      '[aria-invalid="true"]:enabled'
    );
    field?.scrollIntoView?.({ block: "center" });
    field?.focus({ preventScroll: true });
  }, [attempt]);

  return { formRef, focusFirstError };
}

export function SettingsSaveFooter({
  saving,
  updateDisabled,
  onCancel,
  onUpdate,
  children,
}: {
  saving: boolean;
  updateDisabled?: boolean;
  onCancel: () => void;
  onUpdate: () => void;
  children?: ReactNode;
}) {
  const { t } = useTranslation();
  const footer = useRef<HTMLDivElement>(null);
  const message = useRef<HTMLDivElement>(null);

  const hasNotice = !!children;
  useLayoutEffect(() => {
    const actions = footer.current;
    const main = actions?.closest<HTMLElement>("#bb-layout-main");
    if (!actions || !main) return;
    const notice = message.current;
    const form = actions.parentElement!;
    const measure = () => {
      const height = actions.offsetHeight;
      const pin =
        notice && height + notice.offsetHeight <= main.clientHeight / 2;
      if (notice) {
        notice.style.position = pin ? "sticky" : "static";
        notice.style.bottom = `${height}px`;
      }
      // Only fields need clearance; applying scroll padding to the pane also scrolls the sticky buttons.
      form.style.setProperty(
        "--settings-clearance",
        `${height + (pin ? notice.offsetHeight : 0)}px`
      );
    };
    measure();
    if (notice?.style.position === "static")
      notice.scrollIntoView({ block: "nearest" });
    const observer = new ResizeObserver(measure);
    observer.observe(actions);
    observer.observe(main);
    if (notice) observer.observe(notice);
    return () => {
      observer.disconnect();
      form.style.removeProperty("--settings-clearance");
    };
  }, [hasNotice]);

  return (
    <>
      {children && (
        <div ref={message} className="z-10 bg-background py-2">
          {children}
        </div>
      )}
      <StickyActionFooter
        ref={footer}
        contentPadding={false}
        aria-busy={saving}
        left={
          <Button appearance="outline" disabled={saving} onClick={onCancel}>
            {t("common.cancel")}
          </Button>
        }
        right={
          <Button disabled={saving || updateDisabled} onClick={onUpdate}>
            {t("common.update")}
          </Button>
        }
      />
    </>
  );
}
