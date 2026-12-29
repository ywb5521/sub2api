import { apiClient } from './client'

export async function startChat() {
  const { data } = await apiClient.post<{ token?: string }>('/web-chat/session', {})
  if (!data?.token) throw new Error('Web chat unavailable')
  // Open WebUI inside the same-origin iframe reads this storage key.
  localStorage.setItem('token', data.token)
}
