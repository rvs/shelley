<template>
  <div v-if="presenter" class="presenter-strip" data-testid="presenter-strip">
    <span v-if="presenter.working" class="presenter-strip-note">Presenter is working…</span>
    <span v-else-if="presenter.behind" class="presenter-strip-note">
      {{ presenter.behind }} new {{ presenter.behind === 1 ? "message" : "messages" }} since the
      presenter looked
    </span>
    <span v-else class="presenter-strip-note">Presenter is up to date</span>
    <button
      v-if="!presenter.working && presenter.behind"
      class="presenter-strip-btn"
      @click="emit('present')"
    >
      Update
    </button>
    <a
      class="presenter-strip-btn"
      :href="`/c/${presenter.slug || presenter.conversation_id}`"
      @click="openPresenter"
      >Open presenter</a
    >
  </div>
</template>

<script setup lang="ts">
// The presenter of this conversation, when it has one (docs/presenter.md).
import { onUnmounted, ref, watch } from "vue";
import { apiFetch } from "../../services/api";
import { navigateToConversationSlug } from "../composables/subagentLive";

interface Presenter {
  conversation_id: string;
  slug: string;
  working: boolean;
  behind: number;
}

const props = defineProps<{
  conversationId: string | null;
  // Changes whenever the presenter may have: a turn ended, /present was sent.
  refreshKey: unknown;
}>();
const emit = defineEmits<{ present: [] }>();

const presenter = ref<Presenter | null>(null);

let timer: ReturnType<typeof setTimeout> | undefined;
async function load() {
  clearTimeout(timer);
  const id = props.conversationId;
  if (!id) {
    presenter.value = null;
    return;
  }
  const res = await apiFetch(`/api/conversation/${id}/presenter`, "Loading the presenter");
  const out: { presenter: Presenter | null } = await res.json();
  if (id !== props.conversationId) return;
  presenter.value = out.presenter;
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
