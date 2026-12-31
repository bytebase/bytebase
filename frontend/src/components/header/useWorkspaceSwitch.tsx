import { ConnectError } from "@connectrpc/connect";
import { useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { useSwitchWorkspace, useWorkspaceList } from "@/hooks/useAppState";
import type { WorkspaceVerification } from "@/stores/app/types";

type Destination = { workspace: string; redirect: string | (() => void) };

function WorkspaceLabel({ name }: { name: string }) {
  return (
    useWorkspaceList().find((workspace) => workspace.name === name)?.title ||
    name
  );
}

export function useWorkspaceSwitch() {
  const { t } = useTranslation();
  const switchWorkspace = useSwitchWorkspace();
  const [destination, setDestination] = useState<Destination>();
  const [token, setToken] = useState("");
  const [recovery, setRecovery] = useState(false);
  const [code, setCode] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const pending = useRef(false);
  const input = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (token && !busy) input.current?.focus();
  }, [token, recovery, busy]);

  function cancel() {
    if (pending.current) return;
    setToken("");
    setCode("");
    setDestination(undefined);
  }

  async function submit(
    target: Destination,
    verification?: WorkspaceVerification
  ) {
    if (pending.current) return;
    pending.current = true;
    setBusy(true);
    setDestination(target);
    setError("");
    try {
      const challenge = await switchWorkspace(
        target.workspace,
        target.redirect,
        false,
        verification
      );
      if (challenge) {
        setCode("");
        setToken(challenge);
      }
    } catch (e) {
      setError(
        (e instanceof ConnectError && e.rawMessage) ||
          t("oauth2.consent.error-switch-failed")
      );
    } finally {
      pending.current = false;
      setBusy(false);
    }
  }

  const label = t(
    recovery ? "multi-factor.recovery-code" : "multi-factor.auth-code"
  );
  const method = recovery ? "use-recovery-code" : "use-auth-app";
  const valid = recovery ? Boolean(code.trim()) : /^\d{6}$/.test(code);
  return {
    start: (workspace: string, redirect: Destination["redirect"]) => {
      setRecovery(false);
      setCode("");
      setToken("");
      void submit({ workspace, redirect });
    },
    dialog: destination && (
      <Dialog
        open
        onOpenChange={(open) => {
          if (!open) cancel();
        }}
      >
        <DialogContent className="max-w-md">
          <DialogTitle>{t("common.switch-workspace")}</DialogTitle>
          <DialogDescription className="mt-1 wrap-anywhere">
            <WorkspaceLabel name={destination.workspace} />
          </DialogDescription>
          <form
            onSubmit={(event) => {
              event.preventDefault();
              if (token && !valid) return;
              void submit(
                destination,
                token
                  ? {
                      mfaTempToken: token,
                      ...(recovery
                        ? { recoveryCode: code.trim() }
                        : { otpCode: code }),
                    }
                  : undefined
              );
            }}
          >
            {token ? (
              <div className="mt-4 flex flex-col items-start gap-2">
                <label
                  htmlFor="workspace-verification"
                  className="text-sm font-medium"
                >
                  {label}
                </label>
                <p
                  id="verification-description"
                  className="text-sm text-control-light"
                >
                  {t(`multi-factor.other-methods.${method}.description`)}
                </p>
                <Input
                  ref={input}
                  key={method}
                  id="workspace-verification"
                  aria-describedby="verification-description"
                  autoComplete="one-time-code"
                  inputMode={recovery ? "text" : "numeric"}
                  value={code}
                  readOnly={busy}
                  onChange={(event) => {
                    setCode(
                      recovery
                        ? event.target.value
                        : event.target.value.replace(/\D/g, "").slice(0, 6)
                    );
                    setError("");
                  }}
                />
                <Button
                  type="button"
                  appearance="secondary"
                  size="sm"
                  disabled={busy}
                  onClick={() => {
                    setRecovery(!recovery);
                    setError("");
                    setCode("");
                  }}
                >
                  {t(
                    recovery
                      ? "multi-factor.other-methods.use-auth-app.self"
                      : "multi-factor.other-methods.use-recovery-code.self"
                  )}
                </Button>
              </div>
            ) : busy ? (
              <p className="mt-4" role="status">
                {t("common.loading")}
              </p>
            ) : null}
            {error && (
              <Alert variant="error" className="mt-4">
                {error}
              </Alert>
            )}
            {(token || error) && (
              <DialogFooter>
                <Button
                  type="button"
                  appearance="outline"
                  disabled={busy}
                  onClick={cancel}
                >
                  {t("common.cancel")}
                </Button>
                <Button
                  type="submit"
                  disabled={busy || (!!token && !valid)}
                  aria-busy={busy}
                >
                  {t(token ? "common.verify" : "common.retry")}
                </Button>
              </DialogFooter>
            )}
          </form>
        </DialogContent>
      </Dialog>
    ),
  };
}
