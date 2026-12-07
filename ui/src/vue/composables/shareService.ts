// The host's share service (docs/sharing.md): pages published there can be
// opened and commented on by the machine's other users. It is optional, so
// the UI asks once whether it is there.
import { ref } from "vue";
import { apiFetch } from "../../services/api";

export interface SharedPage {
  url: string;
  title: string;
  access: "restricted" | "everyone";
  version: number;
  // What the service suggests improving about the page as published.
  warnings?: string[];
}

export const shareAvailable = ref(false);
// Where people open shared pages in a browser.
export const shareBaseUrl = ref("");

let asked = false;
export function checkShareService(): void {
  if (asked) return;
  asked = true;
  apiFetch("/api/share", "Checking the share service")
    .then((r) => r.json())
    .then((info: { available: boolean; base_url?: string }) => {
      shareAvailable.value = info.available;
      shareBaseUrl.value = info.base_url ?? "";
    })
    .catch((err: unknown) => console.warn(err));
}

export async function publishPage(
  title: string,
  conversationId: string | null,
  files: Record<string, string>,
): Promise<SharedPage> {
  const res = await apiFetch("/api/share/publish", "Sharing failed", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ title, conversation_id: conversationId ?? "", files }),
  });
  return res.json();
}
