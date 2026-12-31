import type { AnchorHTMLAttributes, MouseEvent, ReactNode } from "react";
import { type RouteTarget, router } from "@/app/router";

export type RouterLinkProps = Omit<
  AnchorHTMLAttributes<HTMLAnchorElement>,
  "href"
> & {
  to: RouteTarget;
  children?: ReactNode;
  sidebarVisit?: boolean;
  preventScrollReset?: boolean;
};

export function RouterLink({
  to,
  children,
  onClick,
  target,
  download,
  preventScrollReset,
  sidebarVisit,
  ...props
}: RouterLinkProps) {
  const href = router.resolve(to).href;

  const handleClick = (event: MouseEvent<HTMLAnchorElement>) => {
    onClick?.(event);
    if (
      event.defaultPrevented ||
      event.metaKey ||
      event.ctrlKey ||
      event.shiftKey ||
      event.altKey ||
      event.button !== 0 ||
      (target && target !== "_self") ||
      download != null
    ) {
      return;
    }

    event.preventDefault();
    // Branch instead of always forwarding `{ preventScrollReset: undefined }`:
    // many tests across the app assert the bare `router.push(to)` call shape.
    if (sidebarVisit) {
      void router.push(to, {
        state: { sidebarPath: href },
        preventScrollReset,
      });
    } else if (preventScrollReset) {
      router.push(to, { preventScrollReset });
    } else {
      router.push(to);
    }
  };

  return (
    <a
      {...props}
      href={href}
      target={target}
      download={download}
      onClick={handleClick}
    >
      {children}
    </a>
  );
}
