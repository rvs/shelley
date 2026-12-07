<template>
  <div v-if="pages.length || presenter" class="shared-pages" data-testid="shared-pages">
    <a
      v-for="page in pages"
      :key="page.url"
      class="shared-page"
      :class="{ 'shared-page-draft': page.draft }"
      :href="page.draft ? `${page.url}?draft` : page.url"
      target="_blank"
      rel="noopener"
      :title="page.description || page.title"
    >
      <span class="shared-page-title">{{ page.title }}</span>
      <span class="shared-page-meta">
        {{ page.version ? `v${page.version}` : "not published" }}
        <template v-if="page.open_comments"> · {{ page.open_comments }} open</template>
      </span>
      <span v-if="page.draft" class="shared-page-flag">Review draft</span>
      <span v-if="asks(page)" class="shared-page-flag">
        {{ asks(page) }} {{ asks(page) === 1 ? "question" : "questions" }} for you
      </span>
    </a>

    <button
      v-for="need in research"
      :key="need.id"
      class="shared-pages-btn shared-pages-research"
      :disabled="need.handed"
      :title="`The presenter says this needs finding out: ${need.body}`"
      @click="hand(need)"
    >
      {{ need.handed ? "Research asked" : "Research" }}: {{ need.body }}
    </button>

    <span class="shared-pages-gap"></span>

    <template v-if="presenter">
      <span v-if="presenter.working" class="shared-pages-note">Presenter is working…</span>
      <span v-else-if="presenter.behind" class="shared-pages-note">
        {{ presenter.behind }} new {{ presenter.behind === 1 ? "message" : "messages" }} since the
        presenter looked
      </span>
      <button
        v-if="!presenter.working && presenter.behind"
        class="shared-pages-btn"
        @click="emit('present', '')"
      >
        Update
      </button>
      <a
        class="shared-pages-btn"
        :href="`/c/${presenter.slug || presenter.conversation_id}`"
        @click="openPresenter"
        >Open presenter</a
      >
    </template>
  </div>
</template>

<script setup lang="ts">
// What this conversation has on the host's share service: the pages it
// published and its presenter (docs/sharing-presenter.md).
import { computed, onUnmounted, ref, watch } from "vue";
import { apiFetch } from "../../services/api";
import { navigateToConversationSlug } from "../composables/subagentLive";

interface Need {
  id: number;
  body: string;
  owner: string;
  slug: string;
  // Already sent to this conversation.
  handed?: boolean;
}
interface Page {
  url: string;
  owner: string;
  slug: string;
  title: string;
  description: string;
  version: number;
  open_comments: number;
  draft?: { message: string; changed: string };
  // What the page's Shelley waits on: answers from a person, and research.
  questions?: { id: number; body: string; research?: boolean; handed?: boolean }[];
}
interface Presenter {
  conversation_id: string;
  slug: string;
  working: boolean;
  behind: number;
}

const props = defineProps<{
  conversationId: string | null;
  // Only a top-level conversation can have a presenter.
  // Changes whenever the lists may have: a turn ended, a command was sent.
  refreshKey: unknown;
}>();
const emit = defineEmits<{ present: [intent: string]; research: [need: string] }>();

const pages = ref<Page[]>([]);
const presenter = ref<Presenter | null>(null);
const asks = (page: Page) => (page.questions ?? []).filter((q) => !q.research).length;
const research = computed<Need[]>(() =>
  pages.value.flatMap((page) =>
    (page.questions ?? [])
      .filter((q) => q.research)
      .map((q) => ({ id: q.id, body: q.body, handed: q.handed, owner: page.owner, slug: page.slug })),
  ),
);
// Sends a research need to this conversation, once.
async function hand(need: Need) {
  await apiFetch("/api/share/handed", "Marking the research as asked", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ owner: need.owner, slug: need.slug, id: need.id }),
  });
  emit("research", need.body);
  await load();
}

let timer: ReturnType<typeof setTimeout> | undefined;
async function load() {
  clearTimeout(timer);
  const id = props.conversationId;
  if (!id) {
    pages.value = [];
    presenter.value = null;
    return;
  }
  const res = await apiFetch(`/api/conversation/${id}/pages`, "Loading shared pages");
  const out: { pages: Page[]; presenter: Presenter | null } = await res.json();
  if (id !== props.conversationId) return;
  pages.value = out.pages;
  presenter.value = out.presenter;
  // A working presenter saves drafts at times of its own.
  if (out.presenter?.working) timer = setTimeout(load, 5000);
}
watch(
  () => [props.conversationId, props.refreshKey],
  () => load().catch((err: unknown) => console.warn(err)),
  { immediate: true },
);
onUnmounted(() => clearTimeout(timer));

function openPresenter(e: MouseEvent) {
  if (e.metaKey || e.ctrlKey || e.shiftKey || !presenter.value) return;
  e.preventDefault();
  navigateToConversationSlug(presenter.value.slug || presenter.value.conversation_id);
}
</script>
