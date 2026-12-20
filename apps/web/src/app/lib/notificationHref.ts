import type { AppNotification } from "../api";

export function notificationHref({ href, organization_id }: AppNotification) {
  if (!href) return "/inbox";
  if (!organization_id || !href.startsWith("/pipelines/runs/")) return href;

  const url = new URL(href, window.location.origin);
  url.searchParams.set("org", organization_id);
  return url.pathname + url.search + url.hash;
}
