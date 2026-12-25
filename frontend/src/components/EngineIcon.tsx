import type { ComponentPropsWithoutRef } from "react";
import { EngineIconPath } from "@/components/instance/constants";
import { cn } from "@/lib/utils";
import type { Engine } from "@/types/proto-es/v1/common_pb";
import { engineNameV1 } from "@/utils/v1/engineName";

type EngineIconProps = Omit<ComponentPropsWithoutRef<"img">, "src"> & {
  engine: Engine;
};

export function EngineIcon({
  engine,
  alt = engineNameV1(engine),
  className,
  ...props
}: EngineIconProps) {
  const src = getEngineIconSrc(engine);
  if (!src) {
    return null;
  }

  return (
    <img
      src={src}
      alt={alt}
      className={cn("shrink-0 object-contain", className)}
      {...props}
    />
  );
}

export function getEngineIconSrc(engine: Engine) {
  return EngineIconPath[engine];
}
