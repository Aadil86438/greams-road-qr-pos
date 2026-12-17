import { ref } from 'vue'
import { api } from '@/api/client'
import { playKitchenBell } from '@/utils/format'

export function useKitchenTickets() {
  const tickets = ref([])
  const loading = ref(false)
  const includeServed = ref(false)
  const soundEnabled = ref(false)
  const highlightedIds = ref(new Set())
  const clockOffsetMs = ref(0)

  async function fetchTickets() {
    loading.value = true
    try {
      const data = await api.getKitchenTickets(includeServed.value)
      tickets.value = data.tickets || []
      if (data.serverNow) {
        clockOffsetMs.value = new Date(data.serverNow).getTime() - Date.now()
      }
    } finally {
      loading.value = false
    }
  }

  async function handleWsEvent(msg) {
    if (msg?.eventType === 'NEW_ORDER') {
      if (soundEnabled.value) {
        playKitchenBell()
      }
      const orderId = msg?.payload?.orderId
      if (orderId) {
        highlightedIds.value.add(orderId)
        setTimeout(() => {
          highlightedIds.value.delete(orderId)
        }, 6000)
      }
    }
    await fetchTickets()
  }

  async function advanceTicket(orderId, nextStatus) {
    await api.updateKitchenOrderStatus(orderId, nextStatus)
    await fetchTickets()
  }

  return {
    tickets,
    loading,
    includeServed,
    soundEnabled,
    highlightedIds,
    clockOffsetMs,
    fetchTickets,
    handleWsEvent,
    advanceTicket,
  }
}
