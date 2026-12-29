import { apiClient } from './client'

export async function openChat() {
  const { data } = await apiClient.post<{ token?: string }>('/web-chat/session', {})
  if (!data?.token) throw new Error('Web chat unavailable')
  // Open WebUI uses this storage key. Never copy a Sub2 credential here.
  localStorage.setItem('token', data.token)
  window.location.assign('/chat/')
}
