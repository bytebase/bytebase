import { describe, expect, test } from "vitest";
import { scanCssSource, scanSource } from "./check-ui-guideline.mjs";

describe("check-ui-guideline", () => {
  test("solid commands use the button gap instead of extra icon margins", () => {
    const path = "src/Toolbar.tsx";
    const source = `
      import { Plus as Add } from "lucide-react";
      const actions = <>
        <Button><Add className="size-4 mr-1" />Create</Button>
        <Button appearance="solid"><Add />Create</Button>
        <Button><span className="mr-1">Note</span></Button>
        <div><Add className="mr-1" /></div>
      </>;
    `;
    expect(scanSource(source, path)).toEqual([
      { path, rule: "no-primary-icon-margin", token: "mr-1", count: 1 },
    ]);
  });

  test.each([
    ["text-xl!", "no-off-scale-type"],
    ["text-3xl/9", "no-off-scale-type"],
    ["tracking-tighter", "no-negative-tracking"],
    ["hover:tracking-[-0.01em]", "no-negative-tracking"],
    ["2xl:text-base", "no-viewport-type"],
    ["2xl:text-compact", "no-viewport-type"],
    ["md:text-sm!", "no-viewport-type"],
  ])("rejects typography outside the hierarchy: %s", (token, rule) => {
    const path = "src/Title.tsx";
    expect(scanSource(`<h2 className="${token}" />`, path)).toEqual([
      { path, rule, token, count: 1 },
    ]);
  });

  test("allows role sizes, coarse pointer fields, and responsive layout", () => {
    expect(
      scanSource(
        `<div className="text-2xl! font-semibold md:text-left"><Field className="text-sm pointer-coarse:text-base" /></div>`,
        "src/Title.tsx"
      )
    ).toEqual([]);
  });

  test.each(["Alert", "ProjectPageInfo", "WorkspacePageInfo", "NeonWarning"])(
    "rejects %s action rows outside the actions prop",
    (tag) => {
      expect(
        scanSource(
          `export const Recovery = () => <${tag}><p>Retry the request.</p><div><AlertActions><Retry /></AlertActions></div></${tag}>;`,
          "src/Recovery.tsx"
        )
      ).toEqual([
        {
          path: "src/Recovery.tsx",
          rule: "no-alert-action-children",
          token: "AlertActions",
          count: 1,
        },
      ]);
    }
  );

  test.each(["field-focus", "field-group"])("keeps decorative borders off %s", (field) => {
    const path = "src/Filters.tsx";
    expect(scanSource(`<div className="${field} border border-control-border" />`, path)).toEqual([
      { path, rule: "no-decorative-field-border", token: "border-control-border", count: 1 },
    ]);
    expect(scanSource(`<div className="${field} border border-control-outline"><div className="border-control-border" /></div>`, path)).toEqual([]);
  });

  test.each([
    ['<Alert appearance="caption" actions={<Retry />} />', "no-caption-alert-actions"],
    ['<Alert appearance={"caption"} actions={<Retry />} />', "no-caption-alert-actions"],
    ['<ProjectPageInfo showIcon={false} />', "no-hidden-alert-icon"],
    ['<AlertActions>{failed && <Alert variant="error">Failed</Alert>}</AlertActions>', "no-alert-in-actions"],
    ['<Alert><Button>Retry</Button></Alert>', "no-alert-action-children"],
    ['<Alert><div>{failed && <AlertRetryButton />}</div></Alert>', "no-alert-action-children"],
    ['<Alert description={<AgentPrimaryAction>Retry</AgentPrimaryAction>} />', "no-alert-action-children"],
    ['<Alert><a href="/retry" role="button">Retry</a></Alert>', "no-alert-action-children"],
    ['<Alert actions={<Button>Retry</Button>} />', "require-alert-actions"],
    ['<div><Alert>Failed</Alert><AlertActions><Button /></AlertActions></div>', "no-detached-alert-actions"],
    ['<><Alert description="Failed" /><AlertRetryButton /></>', "no-detached-alert-actions"],
    ['<Alert actions={<AlertActions className="sm:justify-end" />} />', "no-alert-action-layout-override"],
    ['<AlertActions className="flex-row-reverse" />', "no-alert-action-layout-override"],
    ['<Alert><ul><li className="text-error">Failure</li></ul></Alert>', "no-alert-color-override"],
    ['<ProjectPageInfo actions={ready ? <AlertActions /> : <Retry />} />', "require-alert-actions"],
    ['<WorkspacePageInfo actions={<><div><Button /></div></>} />', "require-alert-actions"],
    ['<Alert><div>{failed && <Alert />}</div></Alert>', "no-nested-alert"],
    ['<Alert><span role="alert">Failure</span></Alert>', "no-nested-alert"],
    ['<Alert title={<strong className="text-warning">Title</strong>} />', "no-alert-color-override"],
    ['<Alert appearance="caption" className="max-h-32 overflow-y-auto">Error</Alert>', "no-alert-height-limit"],
    ['<Alert><pre className="sm:line-clamp-3">Error</pre></Alert>', "no-alert-height-limit"],
    ['<Alert variant="warning"><p className="text-error">Evidence</p></Alert>', "no-alert-color-override"],
    ['<Alert variant="error"><div className="text-error/80">Path</div></Alert>', "no-alert-color-override"],
    ['<Alert title={<span className="text-info">Details</span>} />', "no-alert-color-override"],
    ['<Alert variant={severity} description={<p className="text-warning">Details</p>} />', "no-alert-color-override"],
  ])("rejects standalone alert layout overrides: %s", (jsx, rule) => {
    expect(scanSource(`const result = ${jsx};`, "src/Recovery.tsx"))
      .toEqual([expect.objectContaining({ rule, count: 1 })]);
  });

  test.each(["AlertDialogContent", "ConfirmationPopover", "DialogContent", "SheetContent", "ProjectPageLayout", "WorkspacePageLayout"])(
    "rejects standalone FormError in %s without flagging field feedback",
    (surface) => {
      expect(scanSource(
        `const result = <${surface}>
          {failed && <FormError>Save failed</FormError>}
          <FormField><FormError>Required</FormError></FormField>
          <FormError id="limit-error">Invalid limit</FormError>
        </${surface}>;`,
        "src/Recovery.tsx"
      )).toEqual([
        expect.objectContaining({ rule: "no-standalone-form-error", token: surface, count: 1 }),
      ]);
    }
  );

  test.each(["AgentPopoverContent", "PopoverContent"])(
    "checks %s independently of its trigger's alert actions",
    (surface) => {
      const scanPopover = (feedback) => scanSource(
        `const result = <AlertActions>
          <${surface}><div>
            <FormControlGroup><FormError>Invalid limit</FormError></FormControlGroup>
            {failed && ${feedback}}
          </div></${surface}>
        </AlertActions>;`,
        "src/Recovery.tsx"
      );
      expect(scanPopover('<Alert variant="error">Save failed</Alert>')).toEqual([]);
      expect(scanPopover("<FormError>Save failed</FormError>")).toEqual([
        expect.objectContaining({ rule: "no-standalone-form-error", token: surface }),
      ]);
      expect(scanPopover("<AlertActions><Alert>Failed</Alert></AlertActions>")).toEqual([
        expect.objectContaining({ rule: "no-alert-in-actions" }),
      ]);
      expect(scanSource(
        `const result = <Alert>Saved.<${surface}><pre className="max-h-32">Preview</pre></${surface}></Alert>;`,
        "src/Recovery.tsx"
      )).toEqual([]);
    }
  );

  test("allows content-aligned action props and inline captions", () => {
    expect(
      scanSource(
        `export const Recovery = () => <>
          <Alert actions={<AlertActions><Retry /></AlertActions>}>Request failed.</Alert>
          <Alert actions={retry && <AlertActions><Button>Retry</Button></AlertActions>} />
          <Alert actions={actions}><a href="/docs">Details</a></Alert>
          <Alert role="region" title={<span role="alert">Action failed</span>} />
          <Alert actions={<AlertActions><PopoverContent><Alert /></PopoverContent></AlertActions>} />
          <Alert appearance="caption" className="max-h-none line-clamp-none">Field unavailable.</Alert>
          <AlertActions><PrepareAgain /></AlertActions>
        </>;`,
        "src/Recovery.tsx"
      )
    ).toEqual([]);
  });

  test("reports the nested alert without assigning its footer to the parent", () => {
    expect(
      scanSource(
        'export const Recovery = () => <Alert><Alert actions={<AlertActions><Retry /></AlertActions>}>Request failed.</Alert></Alert>;',
        "src/Recovery.tsx"
      )
    ).toEqual([expect.objectContaining({ rule: "no-nested-alert", count: 1 })]);
  });

  test("does not claim actions passed to an embedded tool", () => {
    expect(
      scanSource(
        'export const Recovery = () => <Alert><Details actions={<AlertActions><Inspect /></AlertActions>} /></Alert>;',
        "src/Recovery.tsx"
      )
    ).toEqual([]);
  });

  test("rejects warning body color overrides on shared alerts", () => {
    expect(
      scanSource(
        'export const Warning = () => <Alert variant="warning" className="text-warning-hover">Verification required.</Alert>;',
        "src/Warning.tsx"
      )
    ).toEqual([
      {
        path: "src/Warning.tsx",
        rule: "no-alert-color-override",
        token: "text-warning-hover",
        count: 1,
      },
    ]);
  });

  test("allows neutral warning copy and a warning-colored standalone icon", () => {
    expect(
      scanSource(
        'export const Warning = () => <Alert variant="warning" className="text-main"><WarningIcon className="text-warning-hover" />Verification required.</Alert>;',
        "src/Warning.tsx"
      )
    ).toEqual([]);
  });

  test.each(["xs", "compact", "sm"])("rejects a hand-built text-%s pill", (size) => {
    expect(
      scanSource(
        `export const Status = () => <span className="rounded-full bg-success/10 px-1.5 py-0.5 text-${size}">Active</span>;`,
        "src/Status.tsx"
      )
    ).toEqual([
      {
        path: "src/Status.tsx",
        rule: "no-text-pill",
        token: "rounded-full",
        count: 1,
      },
    ]);
  });

  test("allows circular controls", () => {
    expect(
      scanSource(
        'export const Avatar = () => <span className="size-6 rounded-full bg-accent" />;',
        "src/Avatar.tsx"
      )
    ).toEqual([]);
  });

  test("rejects a Badge that overrides the compact corner", () => {
    expect(
      scanSource(
        'export const Status = () => <Badge className="rounded-full px-1.5 py-0.5 text-xs">Active</Badge>;',
        "src/Status.tsx"
      )
    ).toEqual([
      {
        path: "src/Status.tsx",
        rule: "no-text-pill",
        token: "rounded-full",
        count: 1,
      },
    ]);
  });

  test("allows the lifecycle status stamp pill", () => {
    expect(
      scanSource(
        'export const Status = () => <span className="rounded-full border px-2 py-0.5 text-sm">Deployed</span>;',
        "src/routes/project/plan-detail/components/lifecycle/LifecycleStamp.tsx"
      )
    ).toEqual([]);
  });

  test("reserves elevation for floating menus, popovers and dialogs", () => {
    const source = 'const frame = "shadow-none hover:shadow-sm focus-visible:ring-2";';
    for (const path of ["src/components/ui/button.tsx", "src/components/ui/sheet.tsx", "src/modules/agent/components/ui/AgentTooltip.tsx"]) {
      expect(scanSource(source, path)).toEqual([
        { path, rule: "no-control-shadow", token: "hover:shadow-sm", count: 1 },
      ]);
    }
    expect(scanSource(source, "src/components/ui/popover.tsx")).toEqual([]);
  });

  test.each(["src/components/ui/dialog.tsx", "src/components/SelectionActionBar.tsx"])("allows 8px frames but not partial corners in %s", (path) => {
    expect(scanSource('const frame = "rounded-lg rounded-t-lg";', path)).toEqual([
      { path, rule: "no-off-scale-radius", token: "rounded-t-lg", count: 1 },
    ]);
  });

  test("allows 8px partial corners only on comment cards and their group frames", () => {
    const card =
      'export const Card = () => <div className="rounded-lg border"><div className="rounded-t-lg" /></div>;';
    expect(
      scanSource(card, "src/routes/project/plan-detail/components/threads/CommentThreadCard.tsx")
    ).toEqual([]);
    expect(
      scanSource(card, "src/routes/project/plan-detail/components/threads/InlineThreadComposer.tsx")
    ).toEqual([]);
    expect(
      scanSource(card, "src/routes/project/plan-detail/components/review/ReviewActivityTimeline.tsx")
    ).toEqual([]);
    expect(scanSource(card, "src/Elsewhere.tsx")).toEqual([
      { path: "src/Elsewhere.tsx", rule: "no-off-scale-radius", token: "rounded-lg", count: 1 },
      { path: "src/Elsewhere.tsx", rule: "no-off-scale-radius", token: "rounded-t-lg", count: 1 },
    ]);
    expect(
      scanSource(
        'export const Card = () => <div className="rounded-xl" />;',
        "src/routes/project/plan-detail/components/threads/CommentThreadCard.tsx"
      )
    ).toEqual([
      {
        path: "src/routes/project/plan-detail/components/threads/CommentThreadCard.tsx",
        rule: "no-off-scale-radius",
        token: "rounded-xl",
        count: 1,
      },
    ]);
  });

  test("allows the comment card's corner in the stylesheet that draws its flash, and nowhere else", () => {
    const css = ".bb-thread-card--flash { border-radius: var(--radius-lg); }";
    expect(
      scanCssSource(css, "src/routes/project/plan-detail/components/threads/statementThreads.css")
    ).toEqual([]);
    expect(scanCssSource(css, "src/Elsewhere.css")).toEqual([
      { path: "src/Elsewhere.css", rule: "no-off-scale-radius", token: "border-radius: var(--radius-lg)", count: 1 },
    ]);
  });
});
