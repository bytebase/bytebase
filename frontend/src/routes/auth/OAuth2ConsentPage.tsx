import { Building2, Loader2, UserRound } from "lucide-react";
import type { ReactNode } from "react";
import { useCallback, useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { router } from "@/app/router";
import { AUTH_SIGNIN_MODULE } from "@/app/router/handles";
import { BytebaseLogo } from "@/components/BytebaseLogo";
import { MCPReveal } from "@/components/mcp/MCPMotion";
import { servedRows } from "@/components/mcp/mcpCapabilityRows";
import { isServingMode, readConsentCeiling } from "@/components/mcp/mcpPolicy";
import { Alert, AlertActions } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { useCurrentUser, useWorkspace } from "@/hooks/useAppState";
import { useAppStore } from "@/stores/app";
import type { MCPSetting } from "@/types/proto-es/v1/setting_service_pb";
import { confirmedClientName, consentClientName } from "./consentClientName";
import {
  MCP_CONSENT_ACTION_CLASS,
  MCP_CONSENT_FOOTER_LINE_CLASS,
  MCPConsentActions,
  MCPConsentCard,
  MCPConsentFact,
  MCPConsentFolds,
} from "./MCPConsentCard";
import type { MCPConsentPermissionScope } from "./MCPConsentCeiling";
import {
  MCPConsentCaption,
  MCPConsentFullList,
  MCPConsentPermission,
  MCPConsentWriteCaution,
} from "./MCPConsentCeiling";
import { MCPConsentDisabled } from "./MCPConsentDisabled";
import {
  ALL_CONSENT_PROJECTS,
  type ConsentProjects,
  MCP_CONSENT_PROJECTS_VALUE_ID,
  MCPConsentProjects,
  pickedNoProject,
} from "./MCPConsentProjects";
import type { UndisclosedReason } from "./MCPConsentUndisclosed";
import { MCPConsentUndisclosed } from "./MCPConsentUndisclosed";

const AUTHORIZE_URL = "/api/oauth2/authorize";
const CAUTION_ID = "oauth2-consent-caution";

// Beside the project fields, so that a server too old to read them refuses the
// approval instead of storing one that reaches every project (D20).
const PROJECT_LIMIT_SCOPE = "mcp:selected-projects";

export function OAuth2ConsentPage() {
  const { t } = useTranslation();
  const [loading, setLoading] = useState(true);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState("");
  const [registeredName, setRegisteredName] = useState("");
  // What the workspace's MCP ceiling lets this session do. Every grant this
  // server issues is an MCP grant, so the ceiling decides the POST too — this
  // is the same answer, shown before the person presses Approve.
  //
  // Undefined is not "no policy": it is this page not holding one, which is
  // the state Allow is withheld under.
  const [mcpSetting, setMcpSetting] = useState<MCPSetting | undefined>(
    undefined
  );
  const [retrying, setRetrying] = useState(false);
  // What the person picks where there is a choice; Read and write first (D13).
  const [permission, setPermission] =
    useState<MCPConsentPermissionScope>("mcp:read-write");
  const [projects, setProjects] =
    useState<ConsentProjects>(ALL_CONSENT_PROJECTS);

  const loadWorkspace = useAppStore((state) => state.loadWorkspace);
  const loadWorkspaceList = useAppStore((state) => state.loadWorkspaceList);
  const refreshServerInfo = useAppStore((state) => state.refreshServerInfo);
  const switchWorkspace = useAppStore((state) => state.switchWorkspace);

  const isLoggedIn = useAppStore((s) => s.isLoggedIn());
  // Workspace context shown on the consent card. On SaaS, every Bytebase
  // user belongs to at least one workspace; on self-hosted there's a single
  // implicit workspace. We display it so the user can confirm which
  // workspace this OAuth grant will be bound to.
  const isSaaSMode = useAppStore((state) => state.isSaaSMode());
  const currentWorkspace = useWorkspace();
  const currentUser = useCurrentUser();
  const workspaceList = useAppStore((state) => state.workspaceList);

  // Ensure the app store has loaded the current workspace for the consent
  // card. Idempotent: loadWorkspace returns the cached value when present.
  useEffect(() => {
    void loadWorkspace();
  }, [loadWorkspace]);

  const query = router.currentRoute.value.query;
  const clientId = (query.client_id as string) || "";
  const redirectUri = (query.redirect_uri as string) || "";
  const confirmedName = confirmedClientName(redirectUri);
  const clientName = confirmedName ?? registeredName;
  const oauthState = (query.state as string) || "";
  const codeChallenge = (query.code_challenge as string) || "";
  const codeChallengeMethod = (query.code_challenge_method as string) || "";
  // RFC 8707 resource indicator and RFC 6749 scope, forwarded verbatim from the
  // /authorize redirect. The backend validated them there and re-validates the
  // values this page posts back, so this page only has to not drop them.
  const resource = (query.resource as string) || "";
  const scope = (query.scope as string) || "";

  // Silent: the interceptor's toast names a status code, not a fix, and the
  // card this feeds says the same thing in words the person can act on.
  const readCeiling = useCallback(async (): Promise<MCPSetting | undefined> => {
    try {
      const info = await refreshServerInfo();
      return info?.mcpSetting;
    } catch {
      return undefined;
    }
  }, [refreshServerInfo]);

  const retryCeiling = async () => {
    setRetrying(true);
    setMcpSetting(await readCeiling());
    setRetrying(false);
  };

  const initRef = useRef(false);
  useEffect(() => {
    if (initRef.current) return;
    initRef.current = true;
    if (!isLoggedIn) {
      const returnUrl = router.currentRoute.value.fullPath;
      router.replace({
        name: AUTH_SIGNIN_MODULE,
        query: { redirect: returnUrl },
      });
      return;
    }

    if (!clientId || !redirectUri || !codeChallenge || !codeChallengeMethod) {
      setError(t("oauth2.consent.error-missing-params"));
      setLoading(false);
      return;
    }

    (async () => {
      try {
        const response = await fetch(
          `/api/oauth2/clients/${encodeURIComponent(clientId)}`
        );
        if (!response.ok) {
          const data = await response.json();
          setError(
            data.error_description || t("oauth2.consent.error-client-not-found")
          );
          setLoading(false);
          return;
        }
        const data = await response.json();
        setRegisteredName(
          consentClientName(data.client_name?.trim() || clientId)
        );
      } catch {
        // Same shape as the !response.ok branch above: with no client there is
        // nothing for the policy lookup to enrich, and the render checks
        // loading before error, so falling through would hold the spinner over
        // an error we already have.
        setError(t("oauth2.consent.error-load-failed"));
        setLoading(false);
        return;
      }
      setMcpSetting(await readCeiling());
      setLoading(false);
    })();
  }, [readCeiling]);

  // Prefetch workspace list on SaaS so the picker can render. This runs in
  // its own effect keyed on `isSaaSMode` because actuator's serverInfo may
  // still be loading when the consent page first mounts; running this here
  // (instead of inside the bootstrap effect with `[]` deps) lets us pick up
  // the SaaS signal the moment it resolves true. Failure is non-fatal — the
  // current workspace is still shown without a picker.
  const prefetchRef = useRef(false);
  useEffect(() => {
    if (!isSaaSMode || prefetchRef.current) return;
    prefetchRef.current = true;
    loadWorkspaceList().catch(() => {});
  }, [isSaaSMode, loadWorkspaceList]);

  // Back from the AI tool, the browser can show this page as it was left.
  useEffect(() => {
    const onPageShow = ({ persisted }: PageTransitionEvent) => {
      if (persisted) setSubmitting(false);
    };
    window.addEventListener("pageshow", onPageShow);
    return () => window.removeEventListener("pageshow", onPageShow);
  }, []);

  // Switch the active workspace in-place, preserving the consent flow.
  // Calls switchWorkspace with redirect=false so that
  //   (a) the bb-workspace-switch channel notification is posted on the
  //       store's own channel instance, so the store's onmessage listener
  //       in *this* tab does NOT fire (BroadcastChannel excludes the
  //       source object) — without this we'd race-redirect to the landing
  //       page and lose the OAuth query params;
  //   (b) other tabs still receive the broadcast and refresh as usual.
  // We then reload the consent URL ourselves so the session cookie carries
  // the new workspace_id into the upcoming POST /api/oauth2/authorize.
  const onSwitchWorkspace = async (workspaceName: string | null) => {
    if (!workspaceName || workspaceName === currentWorkspace?.name) return;
    setSubmitting(true);
    try {
      const challenge = await switchWorkspace(workspaceName, false);
      if (challenge) {
        setError(t("oauth2.consent.error-switch-failed"));
        setSubmitting(false);
        return;
      }
      globalThis.location.reload();
    } catch {
      setError(t("oauth2.consent.error-switch-failed"));
      setSubmitting(false);
    }
  };

  // Rendered in BOTH branches. A disabled workspace is exactly when a SaaS
  // user needs the switcher: another workspace may permit MCP, and without it
  // they have to abandon the OAuth flow, switch, and start over.
  const workspaceFact = currentWorkspace ? (
    <MCPConsentFact
      icon={<Building2 className="size-5 text-control-light" />}
      label={t("oauth2.consent.workspace-label")}
    >
      {isSaaSMode && workspaceList.length > 1 ? (
        <Select
          value={currentWorkspace.name}
          onValueChange={onSwitchWorkspace}
          disabled={submitting}
        >
          <SelectTrigger
            size="sm"
            className="w-full"
            aria-label={t("oauth2.consent.workspace-label")}
          >
            <SelectValue className="min-w-0 truncate">
              {(name) => {
                const ws = workspaceList.find((w) => w.name === name);
                return ws?.title || ws?.name || name || "";
              }}
            </SelectValue>
          </SelectTrigger>
          <SelectContent>
            {workspaceList.map((ws) => (
              <SelectItem key={ws.name} value={ws.name}>
                {ws.title || ws.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      ) : (
        <p className="text-sm text-main truncate">
          {currentWorkspace.title || currentWorkspace.name}
        </p>
      )}
    </MCPConsentFact>
  ) : null;

  // Which account the AI tool will act as, for a person with more than one.
  const facts = (
    <>
      {workspaceFact}
      <MCPConsentFact
        icon={<UserRound className="size-5 text-control-light" />}
        label={t("oauth2.consent.account-label")}
      >
        <p className="text-sm text-main truncate">{currentUser.email}</p>
      </MCPConsentFact>
    </>
  );

  const goBack = () => {
    router.back();
  };

  const deny = () => {
    setSubmitting(true);
    const form = document.createElement("form");
    form.method = "POST";
    form.action = AUTHORIZE_URL;
    const fields: [string, string][] = [
      ["client_id", clientId],
      ["redirect_uri", redirectUri],
      ["state", oauthState],
      ["code_challenge", codeChallenge],
      ["code_challenge_method", codeChallengeMethod],
      ["resource", resource],
      ["scope", scope],
      ["action", "deny"],
    ];
    for (const [name, value] of fields) {
      const input = document.createElement("input");
      input.type = "hidden";
      input.name = name;
      input.value = value;
      form.appendChild(input);
    }
    document.body.appendChild(form);
    form.submit();
  };

  // The way out of the one state that has one. undisclosable gets nothing:
  // re-reading returns the same value this page has no word for, and a button
  // that changes nothing reads as a promise that it might. Its two repairs —
  // reload, then ask an admin — are named in its own copy instead.
  const retryFor = (reason: UndisclosedReason): (() => void) | undefined => {
    if (reason !== "unknown") {
      return undefined;
    }
    // Wrapped rather than passed: retryCeiling is async, and handing a
    // Promise-returning function to a `() => void` prop floats the promise
    // (SonarCloud S6544). readCeiling swallows its own failures, so there is no
    // rejection to route anywhere.
    return () => {
      void retryCeiling();
    };
  };

  // Of the five branches below only the last offers a grant.
  if (loading) {
    return (
      <PlainCard>
        <div className="flex justify-center py-8">
          <Loader2 className="size-6 animate-spin" />
        </div>
      </PlainCard>
    );
  }
  if (error) {
    return (
      <PlainCard>
        <Alert
          variant="error"
          description={error}
          actions={
            <AlertActions>
              <Button
                type="button"
                size="sm"
                appearance="outline"
                className="h-auto min-h-7 min-w-0 max-w-full py-1 whitespace-normal wrap-anywhere"
                onClick={goBack}
              >
                {t("common.go-back")}
              </Button>
            </AlertActions>
          }
        />
      </PlainCard>
    );
  }
  // Allow renders only below this line, and only where the page holds a
  // ceiling this bundle can name (BOT-106).
  const ceiling = readConsentCeiling(mcpSetting);
  if (ceiling.kind !== "mode") {
    return (
      <MCPConsentUndisclosed
        reason={ceiling.kind}
        facts={facts}
        onRetry={retryFor(ceiling.kind)}
        retrying={retrying}
        // Not goBack: history leaves the client waiting on a callback that
        // never comes. A deny POST returns access_denied to the registered
        // redirect_uri, which is the answer the OAuth client is blocked on.
        onDismiss={deny}
        dismissing={submitting}
      />
    );
  }
  if (!isServingMode(ceiling.mode)) {
    return (
      <MCPConsentDisabled
        workspaceTitle={currentWorkspace?.title || currentWorkspace?.name || ""}
        facts={facts}
        onDismiss={deny}
        dismissing={submitting}
      />
    );
  }
  // The person chooses only where the workspace serves writes and the client
  // did not ask for reads alone; the form posts what the page shows (D13, D14).
  const policyRows = servedRows(
    ceiling.mode,
    mcpSetting?.customized?.allowedRows
  );
  const choice =
    policyRows.some((row) => row.tier === "write") && !asksForReadsOnly(scope);
  const postedScope: MCPConsentPermissionScope = choice
    ? permission
    : "mcp:read-only";
  const writes = postedScope === "mcp:read-write";
  const allowed = writes
    ? policyRows
    : policyRows.filter((row) => row.tier === "read");
  const noProject = pickedNoProject(projects);
  const allowDescribedBy = [
    noProject && MCP_CONSENT_PROJECTS_VALUE_ID,
    writes && CAUTION_ID,
  ]
    .filter(Boolean)
    .join(" ");
  return (
    <MCPConsentCard
      framed
      title={
        <NamedText i18nKey="oauth2.consent.title" clientName={clientName} />
      }
      label={t("oauth2.consent.mcp.access-label")}
      facts={facts}
      footer={
        <form
          method="POST"
          action={AUTHORIZE_URL}
          onSubmit={() => setSubmitting(true)}
        >
          {/* Not on the button: a disabled button posts nothing. */}
          <Input type="hidden" name="action" value="allow" />
          <Input type="hidden" name="client_id" value={clientId} />
          <Input type="hidden" name="redirect_uri" value={redirectUri} />
          <Input type="hidden" name="state" value={oauthState} />
          <Input type="hidden" name="code_challenge" value={codeChallenge} />
          <Input
            type="hidden"
            name="code_challenge_method"
            value={codeChallengeMethod}
          />
          <Input type="hidden" name="resource" value={resource} />
          <Input
            type="hidden"
            name="scope"
            value={
              projects.all
                ? postedScope
                : `${postedScope} ${PROJECT_LIMIT_SCOPE}`
            }
          />
          {!projects.all &&
            projects.picked.map(({ name }) => (
              <Input key={name} type="hidden" name="project" value={name} />
            ))}
          <MCPConsentCaption />
          <MCPReveal shown={writes}>
            <Alert
              id={CAUTION_ID}
              variant="warning"
              className="rounded-none border-x-0 border-b-0 py-2 shadow-none sm:px-6 sm:py-3"
              description={<MCPConsentWriteCaution allowed={policyRows} />}
            />
          </MCPReveal>
          {!confirmedName && (
            <p
              data-testid="oauth2-consent-name-line"
              className={MCP_CONSENT_FOOTER_LINE_CLASS}
            >
              <NamedText
                i18nKey="oauth2.consent.mcp.unverified"
                clientName={clientName}
              />
            </p>
          )}
          <MCPConsentActions>
            <Button
              type="button"
              appearance="outline"
              size="lg"
              className={MCP_CONSENT_ACTION_CLASS}
              disabled={submitting}
              onClick={deny}
            >
              {t("common.cancel")}
            </Button>
            <Button
              type="submit"
              size="lg"
              className={MCP_CONSENT_ACTION_CLASS}
              disabled={submitting || noProject}
              aria-describedby={allowDescribedBy || undefined}
            >
              {t("oauth2.consent.allow-access")}
            </Button>
          </MCPConsentActions>
        </form>
      }
    >
      <MCPConsentPermission
        choice={choice}
        value={permission}
        onChange={setPermission}
      />
      <MCPConsentFolds>
        <MCPConsentProjects
          value={projects}
          onChange={setProjects}
          allowed={allowed}
        />
        <MCPConsentFullList allowed={allowed} />
      </MCPConsentFolds>
    </MCPConsentCard>
  );
}

/**
 * Whether the client asked for `mcp:read-only` and nothing wider. The scope
 * was validated at /authorize, so every token is a known mode.
 */
const asksForReadsOnly = (scope: string) => {
  const tokens = scope.split(" ").filter(Boolean);
  return tokens.length > 0 && !tokens.includes("mcp:read-write");
};

// Stands in for the name while the title is translated, so the name can be
// laid out on its own in every locale's word order.
const NAME_SLOT = "\uFFFC";

/**
 * Names the client without letting it shape the page: a registered name can be
 * 200 bytes of anything (D4).
 */
function NamedText({
  i18nKey,
  clientName,
}: {
  readonly i18nKey: string;
  readonly clientName: string;
}) {
  const { t } = useTranslation();
  const [before, after = ""] = t(i18nKey, {
    clientName: NAME_SLOT,
  }).split(NAME_SLOT);
  return (
    <>
      {before}
      <bdi className="inline-clamp-2 max-w-full align-bottom wrap-anywhere">
        {clientName}
      </bdi>
      <span>{after}</span>
    </>
  );
}

/** Loading, and an error that leaves nothing to decide. */
function PlainCard({ children }: { readonly children: ReactNode }) {
  return (
    <div className="min-h-dvh flex flex-col items-center justify-center gap-8 px-4 py-8">
      <BytebaseLogo />
      <div
        data-testid="oauth2-consent-card"
        className="w-full max-w-2xl rounded-sm border border-control-border bg-background p-6"
      >
        {children}
      </div>
    </div>
  );
}
