import type { NotificationEvent } from "../../../types";

function notifTitle(hostname: string, slug: string): string {
  if (hostname && slug) return `${hostname}: ${slug}`;
  return hostname || slug || "Shelley";
}

export function browserNotificationHandler(event: NotificationEvent): void {
  if (typeof Notification === "undefined") return;
  if (Notification.permission !== "granted") return;
  // News from elsewhere (a comment on a shared page) is worth showing even
  // when this tab is in front: nothing on screen changes to tell of it.
  if (event.type === "notice") {
    const n = new Notification(event.payload?.title || "Shelley", { body: event.payload?.body || "" });
    const url = event.payload?.url;
    if (url) n.onclick = () => window.open(url, "_blank", "noopener");
    return;
  }
  if (!document.hidden) return;

  const hostname = event.payload?.hostname || window.__SHELLEY_INIT__?.hostname || "localhost";
  const slug = event.payload?.conversation_title || "";

  switch (event.type) {
    case "agent_done": {
      const body = event.payload?.final_response || "Agent finished";
      new Notification(notifTitle(hostname, slug), {
        body,
        tag: `shelley-done-${event.conversation_id}`,
      });
      break;
    }
    case "agent_error": {
      const body = event.payload?.error_message || "Agent error";
      new Notification(notifTitle(hostname, "error"), {
        body,
        tag: `shelley-error-${event.conversation_id}`,
      });
      break;
    }
  }
}
