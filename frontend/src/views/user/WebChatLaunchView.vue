<template>
  <AppLayout>
    <div class="flex min-h-[50vh] items-center justify-center px-4">
      <div class="w-full max-w-md rounded-2xl border border-gray-200 bg-white p-6 text-center shadow-sm dark:border-dark-700 dark:bg-dark-900">
        <template v-if="!error">
          <LoadingSpinner class="mx-auto" />
          <p class="mt-4 text-sm text-gray-500 dark:text-dark-300">{{ t('webChat.loading') }}</p>
        </template>
        <template v-else>
          <h1 class="text-base font-semibold text-gray-900 dark:text-white">{{ t('webChat.title') }}</h1>
          <p class="mt-2 text-sm text-red-500">{{ error }}</p>
          <button class="btn btn-primary btn-sm mt-4" @click="start">{{ t('webChat.start') }}</button>
        </template>
      </div>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import { openChat } from '@/api/webChat'

const { t } = useI18n()
const error = ref('')

async function start() {
  error.value = ''
  try {
    await openChat()
  } catch {
    error.value = t('webChat.error')
  }
}

onMounted(start)
</script>
