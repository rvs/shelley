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
}

export const shareAvailable = ref(false);

let asked = false;
export function checkShareService(): void {
  if (asked) return;
  asked = true;
  apiFetch("/api/share", "Checking the share service")
    .then((r) => r.json())
    .then((info: { available: boolean }) => {
      shareAvailable.value = info.available;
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
