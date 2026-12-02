// A semantic type icon is an emoji or a base64 image data URL.
export function SemanticTypeIcon({ icon }: { icon: string }) {
  return (
    <span className="inline-flex size-6 shrink-0 items-center justify-center">
      {!icon ? (
        <span className="text-control-placeholder">-</span>
      ) : icon.startsWith("data:") ? (
        <img src={icon} className="size-full object-contain" alt="" />
      ) : (
        <span className="text-base leading-6">{icon}</span>
      )}
    </span>
  );
}
