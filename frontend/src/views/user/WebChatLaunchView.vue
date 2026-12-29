<template>
  <AppLayout>
    <div class="web-chat-page-layout">
      <div class="card flex-1 min-h-0 overflow-hidden">
        <div v-if="error" class="flex h-full flex-col items-center justify-center gap-3 p-8 text-center">
          <h1 class="text-base font-semibold text-gray-900 dark:text-white">{{ t('webChat.title') }}</h1>
          <p class="text-sm text-red-500">{{ error }}</p>
          <button class="btn btn-primary btn-sm" @click="start">{{ t('webChat.start') }}</button>
        </div>
        <div v-else-if="!ready" class="flex h-full items-center justify-center gap-3 py-12 text-sm text-gray-500 dark:text-dark-300">
          <LoadingSpinner />
          <span>{{ t('webChat.loading') }}</span>
        </div>
        <iframe
          v-if="ready"
          src="/chat/"
          class="web-chat-embed-frame"
          title="Web Chat"
          allow="clipboard-read; clipboard-write; microphone; camera"
          allowfullscreen
        ></iframe>
      </div>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import { startChat } from '@/api/webChat'

const { t } = useI18n()
const ready = ref(false)
const error = ref('')

async function start() {
  error.value = ''
  try {
    await startChat()
    ready.value = true
  } catch {
    error.value = t('webChat.error')
  }
}

onMounted(start)
</script>

<style scoped>
.web-chat-page-layout {
  @apply flex flex-col;
  height: calc(100vh - 64px - 4rem);
}

.web-chat-embed-frame {
  display: block;
  width: 100%;
  height: 100%;
  border: 0;
}
</style>
