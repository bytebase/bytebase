// A semantic type icon is an emoji or a base64 image data URL.
export function SemanticTypeIcon({ icon }: { icon: string }) {
  if (!icon) {
    return <span className="text-control-placeholder">-</span>;
  }
  if (icon.startsWith("data:")) {
    return <img src={icon} className="size-6 object-contain" alt="" />;
  }
  return <span className="text-base leading-6">{icon}</span>;
}
