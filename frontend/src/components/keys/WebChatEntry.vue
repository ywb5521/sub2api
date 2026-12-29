<template>
  <div v-if="enabled" class="card">
    <div class="flex flex-wrap items-center gap-3 px-4 py-3">
      <div class="flex h-12 w-12 flex-shrink-0 items-center justify-center rounded-xl bg-primary-100 dark:bg-primary-900/30">
        <Icon name="chat" size="lg" class="text-primary-600 dark:text-primary-400" />
      </div>
      <div class="min-w-0 flex-1">
        <h2 class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('webChat.title') }}</h2>
        <p class="mt-1 text-xs text-gray-500 dark:text-dark-300">{{ t('webChat.hint') }}</p>
      </div>
      <button class="btn btn-primary btn-sm" :disabled="busy" data-testid="dashboard-chat" @click="start">
        {{ t('webChat.start') }}
      </button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { apiClient } from '@/api/client'
import Icon from '@/components/icons/Icon.vue'
import { openChat } from '@/api/webChat'
import { useAppStore } from '@/stores/app'

const { t } = useI18n()
const app = useAppStore()
const enabled = ref(false)
const busy = ref(false)

onMounted(async () => {
  try {
    const res = await apiClient.get<{ enabled: boolean }>('/web-chat/status')
    enabled.value = res.data?.enabled === true
  } catch { /* Optional integration. */ }
})

async function start() {
  if (busy.value || !enabled.value) return
  busy.value = true
  try {
    await openChat()
  } catch {
    app.showError(t('webChat.error'))
  } finally {
    busy.value = false
  }
}

defineExpose({ enabled, busy, start })
</script>
