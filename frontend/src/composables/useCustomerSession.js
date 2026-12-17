import { computed, ref } from 'vue'
import { api } from '@/api/client'
import { newIdempotencyKey } from '@/utils/format'

export function useCustomerSession(tableTokenRef) {
  const loading = ref(true)
  const actionLoading = ref(false)
  const errorMsg = ref('')
  const resolveInfo = ref(null)
  const sessionState = ref(null)
  const menu = ref({ categories: [], items: [], modifierGroups: [], branch: null })
  const sessionRevokedNotice = ref('')

  const isAuthorized = computed(() => Boolean(sessionState.value?.session?.id))
  const cart = computed(() => sessionState.value?.cart || { items: [], itemCount: 0, subtotalPaise: 0, version: 1 })
  const orders = computed(() => sessionState.value?.orders || [])
  const bill = computed(() => sessionState.value?.bill || null)
  const table = computed(() => sessionState.value?.table || resolveInfo.value?.table || null)
  const branch = computed(() => sessionState.value?.branch || resolveInfo.value?.branch || null)

  let mutationSeq = 0
  let inFlightRefresh = null
  let cartQueue = Promise.resolve()

  function applySessionState(nextState) {
    if (!nextState) {
      sessionState.value = null
      return
    }
    const curCart = sessionState.value?.cart
    const nextCart = nextState?.cart
    if (curCart && nextCart && curCart.id === nextCart.id && nextCart.version < curCart.version) {
      sessionState.value = { ...nextState, cart: curCart }
      return
    }
    sessionState.value = nextState
  }

  async function init() {
    loading.value = true
    errorMsg.value = ''
    sessionRevokedNotice.value = ''
    try {
      const info = await api.resolveTableQR(tableTokenRef.value)
      resolveInfo.value = info
      if (info.isAuthorizedDevice) {
        await loadAuthorizedData()
      }
    } catch (err) {
      errorMsg.value = err.message || 'Unable to load table QR'
    } finally {
      loading.value = false
    }
  }

  async function loadAuthorizedData() {
    const seqAtStart = mutationSeq
    const [sess, menuData] = await Promise.all([api.getCustomerSession(), api.getCustomerMenu()])
    if (seqAtStart === mutationSeq) {
      applySessionState(sess)
    }
    menu.value = menuData
  }

  async function refreshSession({ force = false } = {}) {
    if (inFlightRefresh && !force) {
      return inFlightRefresh
    }
    const seqAtStart = mutationSeq
    const p = (async () => {
      try {
        const fresh = await api.getCustomerSession()
        // Never let an older GET /session overwrite state after a newer mutation completed.
        if (seqAtStart === mutationSeq) {
          applySessionState(fresh)
        }
        return fresh
      } catch (err) {
        if (err.code === 'ERR_AUTH_003' || err.status === 401) {
          sessionRevokedNotice.value = err.message || 'Your session is no longer active.'
          sessionState.value = null
          await init()
        }
        throw err
      } finally {
        if (inFlightRefresh === p) {
          inFlightRefresh = null
        }
      }
    })()
    inFlightRefresh = p
    return p
  }

  async function startSession(pin) {
    actionLoading.value = true
    try {
      mutationSeq += 1
      const state = await api.startTableSession(tableTokenRef.value, pin)
      applySessionState(state)
      menu.value = await api.getCustomerMenu()
      resolveInfo.value = await api.resolveTableQR(tableTokenRef.value)
      return state
    } finally {
      actionLoading.value = false
    }
  }

  async function recoverSession(pin) {
    actionLoading.value = true
    try {
      mutationSeq += 1
      const state = await api.recoverTableSession(tableTokenRef.value, pin)
      applySessionState(state)
      menu.value = await api.getCustomerMenu()
      resolveInfo.value = await api.resolveTableQR(tableTokenRef.value)
      return state
    } finally {
      actionLoading.value = false
    }
  }

  function mutateCart(payload) {
    const run = async () => {
      actionLoading.value = true
      try {
        const execute = async () => {
          mutationSeq += 1
          const updatedCart = await api.mutateCartItem({
            ...payload,
            expectedCartVersion: cart.value?.version,
          })
          if (sessionState.value) {
            applySessionState({ ...sessionState.value, cart: updatedCart })
          }
          return updatedCart
        }

        try {
          return await execute()
        } catch (err) {
          if (err.code === 'ERR_DB_004') {
            await refreshSession({ force: true })
            // If adding a new line item (not editing/deleting a specific cartItemId),
            // retry once with the fresh server cart version.
            if (!payload.cartItemId) {
              return await execute()
            }
          } else if (err.code === 'ERR_AUTH_003') {
            await refreshSession({ force: true })
          }
          throw err
        }
      } finally {
        actionLoading.value = false
      }
    }

    const next = cartQueue.then(run, run)
    cartQueue = next.catch(() => {})
    return next
  }

  async function discardCart() {
    actionLoading.value = true
    try {
      mutationSeq += 1
      const updatedCart = await api.discardCart()
      if (sessionState.value) {
        applySessionState({ ...sessionState.value, cart: updatedCart })
      }
      return updatedCart
    } finally {
      actionLoading.value = false
    }
  }

  async function submitOrder(idemKey = newIdempotencyKey()) {
    actionLoading.value = true
    try {
      mutationSeq += 1
      const res = await api.submitCustomerOrder(idemKey)
      await refreshSession({ force: true })
      return res
    } finally {
      actionLoading.value = false
    }
  }

  async function generateBill(idemKey = newIdempotencyKey()) {
    actionLoading.value = true
    try {
      mutationSeq += 1
      const b = await api.generateBill(idemKey)
      await refreshSession({ force: true })
      return b
    } finally {
      actionLoading.value = false
    }
  }

  async function reopenMenu() {
    actionLoading.value = true
    try {
      mutationSeq += 1
      const state = await api.reopenMenu()
      applySessionState(state)
      return state
    } finally {
      actionLoading.value = false
    }
  }

  async function payOnline(method, pin, idemKey = newIdempotencyKey()) {
    actionLoading.value = true
    try {
      mutationSeq += 1
      const b = await api.payOnlineDemo(method, pin, idemKey)
      await refreshSession({ force: true })
      return b
    } catch (err) {
      await refreshSession({ force: true }).catch(() => {})
      throw err
    } finally {
      actionLoading.value = false
    }
  }

  async function selectCash() {
    actionLoading.value = true
    try {
      mutationSeq += 1
      const b = await api.selectCashPayment()
      await refreshSession({ force: true })
      return b
    } finally {
      actionLoading.value = false
    }
  }

  async function switchToOnline() {
    actionLoading.value = true
    try {
      mutationSeq += 1
      const b = await api.switchToOnlinePayment()
      await refreshSession({ force: true })
      return b
    } finally {
      actionLoading.value = false
    }
  }

  return {
    loading,
    actionLoading,
    errorMsg,
    resolveInfo,
    sessionState,
    menu,
    sessionRevokedNotice,
    isAuthorized,
    cart,
    orders,
    bill,
    table,
    branch,
    init,
    refreshSession,
    startSession,
    recoverSession,
    mutateCart,
    discardCart,
    submitOrder,
    generateBill,
    reopenMenu,
    payOnline,
    selectCash,
    switchToOnline,
  }
}
