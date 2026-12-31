import { ListPlus, Send, Square } from "lucide-react";
import { type ReactNode, type RefObject, useCallback, useEffect } from "react";
import { useTranslation } from "react-i18next";
import { agentComposerSize } from "@/components/ui/styles.stylex";
import { cn } from "@/lib/utils";
import type { AgentChat } from "../logic/types";
import { AgentComposer } from "./AgentComposer";
import { AgentComposerAction } from "./AgentComposerAction";
import { AgentContextPicker } from "./AgentContextPicker";
import {
  AgentMentionTextarea,
  type AgentMentionTextareaProps,
} from "./AgentMentionTextarea";
import { AgentTokenUsage } from "./AgentTokenUsage";

interface AgentChatboxProps {
  containerRef?: RefObject<HTMLDivElement | null>;
  textareaProps: AgentMentionTextareaProps;
  placeholder: string;
  keyboardHint?: string;
  processing?: boolean;
  allowQueue?: boolean;
  footer: ReactNode;
  onSend: () => void;
  sendDisabled: boolean;
  sendLabel?: string;
  onStop?: () => void;
  stopDisabled?: boolean;
  children?: ReactNode;
}

interface AgentChatboxFooterProps {
  context?: string;
  contextTitle?: string;
  workspace?: { name: string; title: string };
  contextDisabled: boolean;
  contextReadOnly?: boolean;
  onSelectContext: (context: string) => boolean;
  chat: AgentChat | null;
  pendingAttemptId?: string;
  showEmptyUsage?: boolean;
}

export function AgentChatbox({
  containerRef,
  textareaProps,
  placeholder,
  keyboardHint,
  processing = false,
  allowQueue = false,
  footer,
  onSend,
  sendDisabled,
  sendLabel,
  onStop,
  stopDisabled = false,
  children,
}: AgentChatboxProps) {
  const { t } = useTranslation();
  const { textareaRef, value } = textareaProps;
  const queueing = processing && allowQueue;
  const autoResize = useCallback(() => {
    const el = textareaRef.current;
    if (!el) return;

    el.style.height = "auto";

    const styles = window.getComputedStyle(el);
    const minHeight =
      Number.parseFloat(styles.minHeight) || el.getBoundingClientRect().height;
    const borderHeight = el.offsetHeight - el.clientHeight;
    const composerElement = el.closest<HTMLElement>("[data-agent-composer]");
    const preferredMinHeight =
      (composerElement?.clientWidth ?? 0) >= agentComposerSize.expandedMinWidth
        ? Math.max(minHeight, agentComposerSize.expandedInputHeight)
        : minHeight;
    const desiredHeight = Math.max(
      preferredMinHeight,
      el.scrollHeight + borderHeight
    );
    const composer = containerRef?.current ?? composerElement;
    const parent = composer?.parentElement;
    // Flex containers can shrink while their textarea and footer still overflow.
    const composerChrome = composer
      ? Math.max(
          0,
          Math.max(
            composer.offsetHeight,
            composer.scrollHeight +
              composer.offsetHeight -
              composer.clientHeight
          ) - el.offsetHeight
        )
      : 0;
    const pixels = (value: string) => Number.parseFloat(value) || 0;
    const siblings = parent
      ? Array.from(parent.children).filter((child) => {
          if (child === composer) return false;
          const style = window.getComputedStyle(child);
          return (
            style.display !== "none" &&
            style.position !== "absolute" &&
            style.position !== "fixed"
          );
        })
      : [];
    const siblingSpace = siblings.reduce((height, child) => {
      const style = window.getComputedStyle(child);
      return (
        height +
        Math.max(
          pixels(style.minHeight),
          pixels(style.paddingTop) +
            pixels(style.paddingBottom) +
            pixels(style.borderTopWidth) +
            pixels(style.borderBottomWidth)
        ) +
        pixels(style.marginTop) +
        pixels(style.marginBottom)
      );
    }, 0);
    const parentStyle = parent ? window.getComputedStyle(parent) : null;
    const parentSpace = parentStyle
      ? pixels(parentStyle.paddingTop) +
        pixels(parentStyle.paddingBottom) +
        pixels(parentStyle.rowGap) * siblings.length
      : 0;
    const availableHeight = parent
      ? parent.clientHeight - composerChrome - siblingSpace - parentSpace
      : 0;
    const maxHeight =
      availableHeight > 0
        ? Math.max(minHeight, availableHeight)
        : desiredHeight;
    const nextHeight = Math.min(desiredHeight, maxHeight);

    el.style.height = `${nextHeight}px`;
    el.style.overflowY = desiredHeight > maxHeight ? "auto" : "hidden";
  }, [containerRef, textareaRef]);

  useEffect(() => {
    autoResize();
  }, [value, autoResize]);

  useEffect(() => {
    document.fonts?.addEventListener("loadingdone", autoResize);
    return () => document.fonts?.removeEventListener("loadingdone", autoResize);
  }, [autoResize]);

  useEffect(() => {
    const composer =
      containerRef?.current ??
      textareaRef.current?.closest<HTMLElement>("[data-agent-composer]");
    const parent = composer?.parentElement;
    if (!composer || !parent || typeof ResizeObserver === "undefined") return;

    const observer = new ResizeObserver(autoResize);
    observer.observe(composer);
    observer.observe(parent);
    return () => observer.disconnect();
  }, [autoResize, containerRef, textareaRef]);

  return (
    <AgentComposer
      footer={footer}
      action={
        <div
          className="flex shrink-0 flex-nowrap items-center justify-end gap-2"
          data-agent-composer-actions
        >
          {processing && (
            <AgentComposerAction
              icon={Square}
              variant={queueing ? "default" : "destructive"}
              appearance={queueing ? "outline" : "solid"}
              disabled={stopDisabled}
              onClick={onStop}
            >
              {t("agent.stop")}
            </AgentComposerAction>
          )}
          {(!processing || queueing) && (
            <AgentComposerAction
              icon={queueing ? ListPlus : Send}
              data-agent-send
              disabled={sendDisabled}
              onClick={onSend}
            >
              {sendLabel ??
                t(queueing ? "agent.follow-up-queue.enqueue" : "agent.send")}
            </AgentComposerAction>
          )}
        </div>
      }
    >
      <div className="relative w-full">
        {!textareaProps.value && (
          <div
            className="pointer-events-none absolute inset-x-3 inset-y-0 z-10 flex items-start truncate pt-2 text-sm leading-5 text-control-light"
            aria-hidden="true"
            data-agent-input-placeholder
          >
            {processing && !queueing
              ? t("agent.input-processing-placeholder")
              : placeholder}
          </div>
        )}
        <AgentMentionTextarea
          aria-description={keyboardHint}
          title={keyboardHint}
          {...textareaProps}
          size="md"
          rows={1}
          placeholder={undefined}
          className={cn(
            "block h-9 min-h-9 w-full resize-none overflow-y-hidden border-0 focus:border-0 focus:ring-0 disabled:bg-transparent",
            textareaProps.className
          )}
        />
        {children}
      </div>
    </AgentComposer>
  );
}

export function AgentChatboxFooter({
  context,
  contextTitle,
  workspace,
  contextDisabled,
  contextReadOnly = false,
  onSelectContext,
  chat,
  pendingAttemptId,
  showEmptyUsage = false,
}: AgentChatboxFooterProps) {
  return (
    <div
      className="@container/agent-metadata flex min-w-0 flex-1 flex-nowrap items-center justify-between gap-2 text-xs text-control-light"
      data-agent-input-footer
    >
      <AgentContextPicker
        context={context}
        contextTitle={contextTitle}
        workspace={workspace}
        disabled={contextDisabled || contextReadOnly}
        onSelect={onSelectContext}
      />
      <AgentTokenUsage
        key={chat?.id}
        chat={chat}
        pendingAttemptId={pendingAttemptId}
        showEmpty={showEmptyUsage}
      />
    </div>
  );
}
