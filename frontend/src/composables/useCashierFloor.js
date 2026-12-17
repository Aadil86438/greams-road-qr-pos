import { ref } from 'vue'
import { api } from '@/api/client'
import { newIdempotencyKey } from '@/utils/format'

export function useCashierFloor() {
  const tables = ref([])
  const orders = ref([])
  const revenue = ref(null)
  const selectedTableDetail = ref(null)
  const loading = ref(false)
  const detailLoading = ref(false)

  async function fetchFloor(dateStr = '') {
    loading.value = true
    try {
      const data = await api.getCounterFloor()
      tables.value = data.tables || []
      orders.value = data.orders || []
      if (dateStr) {
        revenue.value = await api.getCounterRevenue(dateStr)
      } else {
        revenue.value = data.revenue || null
      }
    } finally {
      loading.value = false
    }
  }

  async function fetchTableDetail(tableId) {
    if (!tableId) return
    detailLoading.value = true
    try {
      selectedTableDetail.value = await api.getTableDetail(tableId)
    } finally {
      detailLoading.value = false
    }
  }

  async function serveOrder(orderId, activeTableId) {
    await api.serveOrder(orderId)
    await fetchFloor()
    if (activeTableId) await fetchTableDetail(activeTableId)
  }

  async function confirmCash(billId, activeTableId) {
    await api.confirmCashReceived(billId, newIdempotencyKey())
    await fetchFloor()
    if (activeTableId) await fetchTableDetail(activeTableId)
  }

  async function closePaidToCleaning(tableId) {
    await api.closePaidSession(tableId)
    await fetchFloor()
    await fetchTableDetail(tableId)
  }

  async function markTableAvailable(tableId) {
    await api.markTableReady(tableId)
    await fetchFloor()
    await fetchTableDetail(tableId)
  }

  async function forceCloseTable(tableId, reason) {
    await api.forceCloseTable(tableId, reason)
    await fetchFloor()
    await fetchTableDetail(tableId)
  }

  return {
    tables,
    orders,
    revenue,
    selectedTableDetail,
    loading,
    detailLoading,
    fetchFloor,
    fetchTableDetail,
    serveOrder,
    confirmCash,
    closePaidToCleaning,
    markTableAvailable,
    forceCloseTable,
  }
}
