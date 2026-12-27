import { createContextValues } from "@connectrpc/connect";
import { useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { authServiceClientConnect } from "@/api";
import { silentContextKey } from "@/api/context-key";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogTitle,
} from "@/components/ui/dialog";
import { useCurrentUser } from "@/hooks/useAppState";
import { useAppStore } from "@/stores/app";
import { storageKeyLastActivity } from "@/utils/storage-keys";

const MINUTE_MS = 60 * 1000;
const WARNING_MINUTES = 3;
// API responses do not count: the page also sends requests by itself.
const ACTIVITY_EVENTS = ["click", "keydown", "popstate"] as const;

// Infinity when the timeout is off.
const getTimeoutMS = () => {
  const { inactiveSessionTimeout } = useAppStore
    .getState()
    .getWorkspaceProfile();
  const seconds = Number(inactiveSessionTimeout?.seconds ?? 0);
  return seconds > 0 ? seconds * 1000 : Infinity;
};

const reportActivity = () =>
  authServiceClientConnect.reportActivity(
    {},
    { contextValues: createContextValues().set(silentContextKey, true) }
  );

// Tracks when the person was last active, reports it to the server, which enforces the
// inactivity timeout, and warns before signing them out. Tabs share the last activity.
export function InactiveRemindModal() {
  const { t } = useTranslation();
  const storageKey = storageKeyLastActivity(useCurrentUser().email);
  const [showWarning, setShowWarning] = useState(false);
  const stayRef = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    let lastActivity = 0;
    let lastReport = 0;
    let unreported = false;

    const record = () => {
      lastActivity = Date.now();
      unreported = true;
      try {
        localStorage.setItem(storageKey, String(lastActivity));
      } catch {
        // Without room in storage, each tab tracks its own activity.
      }
    };
    const idleLongerThan = (ms: number) => {
      const shared = Number(localStorage.getItem(storageKey)) || 0;
      return Date.now() - Math.max(lastActivity, shared) > ms;
    };
    const isIdle = () => idleLongerThan(getTimeoutMS());

    const tick = () => {
      if (isIdle()) {
        stop();
        void useAppStore.getState().logout({ idle: true });
        return;
      }
      const now = Date.now();
      const timeoutMS = getTimeoutMS();
      // The API accepts timeouts shorter than the settings page does, so warn and report
      // no later than halfway through.
      setShowWarning(
        idleLongerThan(
          Math.max(timeoutMS - WARNING_MINUTES * MINUTE_MS, timeoutMS / 2)
        )
      );
      if (
        unreported &&
        now - lastReport >= Math.min(MINUTE_MS, timeoutMS / 2)
      ) {
        unreported = false;
        lastReport = now;
        reportActivity().catch(() => {
          unreported = true;
        });
      }
    };
    // A computer that wakes up can deliver a click before the timer fires. Past the
    // limit, that click must not count.
    const onActivity = () => (isIdle() ? tick() : record());

    const timer = setInterval(tick, 1000);
    for (const event of ACTIVITY_EVENTS) {
      window.addEventListener(event, onActivity, { capture: true });
    }
    const stop = () => {
      clearInterval(timer);
      for (const event of ACTIVITY_EVENTS) {
        window.removeEventListener(event, onActivity, { capture: true });
      }
    };

    // Signing in or opening a page is activity. The server has already refused the page
    // if the session was idle.
    record();
    tick();
    return stop;
  }, [storageKey]);

  if (!showWarning) return null;

  return (
    <Dialog open>
      <DialogContent className="max-w-lg" initialFocus={stayRef}>
        <DialogTitle>{t("auth.inactive-modal.title")}</DialogTitle>
        <DialogDescription className="mt-1">
          {t("auth.inactive-modal.description", { minutes: WARNING_MINUTES })}
        </DialogDescription>
        <DialogFooter>
          <Button
            appearance="secondary"
            onClick={() => useAppStore.getState().logout()}
          >
            {t("common.logout")}
          </Button>
          {/* The click itself is the activity that keeps the session. */}
          <Button ref={stayRef} onClick={() => setShowWarning(false)}>
            {t("auth.inactive-modal.stay-signed-in")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
