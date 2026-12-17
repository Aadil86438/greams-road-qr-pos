<script setup>
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import {
  Search,
  ShoppingBag,
  Clock,
  Receipt,
  UtensilsCrossed,
  ClipboardList,
  Smartphone,
  Sparkles,
  AlertTriangle,
  Plus,
} from 'lucide-vue-next'
import { useCustomerSession } from '@/composables/useCustomerSession'
import { useWebSocket } from '@/composables/useWebSocket'
import { useNotifications } from '@/composables/useNotifications'
import { formatPaise } from '@/utils/format'
import ConnectionBadge from '@/components/common/ConnectionBadge.vue'
import ProductArtwork from '@/components/common/ProductArtwork.vue'
import PinEntryScreen from '@/components/customer/PinEntryScreen.vue'
import ProductSheet from '@/components/customer/ProductSheet.vue'
import CartSheet from '@/components/customer/CartSheet.vue'
import OrderTracker from '@/components/customer/OrderTracker.vue'
import BillPaymentView from '@/components/customer/BillPaymentView.vue'

const route = useRoute()
const notify = useNotifications()
const tableToken = computed(() => String(route.params.tableToken || ''))

const {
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
} = useCustomerSession(tableToken)

const activeTab = ref('menu') // menu | orders | bill
const selectedCatId = ref(0)
const searchQuery = ref('')
const pinError = ref('')

const sheetOpen = ref(false)
const sheetItem = ref(null)
const editingCartItem = ref(null)
const cartOpen = ref(false)

const unsubmittedGuardOpen = ref(false)
const confirmBillOpen = ref(false)

const ws = useWebSocket('customer', {
  onEvent: async (msg) => {
    if (msg?.eventType === 'SESSION_CLOSED') {
      if (bill.value?.status === 'PAID') {
        return
      }
      notify.info('This table session has been closed by staff.')
      await init()
      return
    }
    if (msg?.eventType === 'SESSION_RECOVERED') {
      await refreshSession().catch(() => {})
      return
    }
    await refreshSession().catch(() => {})
    if (msg?.eventType === 'PAYMENT_SUCCEEDED') {
      activeTab.value = 'bill'
      notify.success('Payment confirmed! Here is your digital receipt.')
    }
  },
  onReconnect: () => {
    if (isAuthorized.value) {
      refreshSession().catch(() => {})
    }
  },
})

watch(
  isAuthorized,
  (ok) => {
    if (ok) {
      ws.connect()
      if (bill.value) {
        activeTab.value = 'bill'
      }
    }
  },
  { immediate: true }
)

watch(
  () => bill.value?.id,
  (newId, oldId) => {
    if (newId && newId !== oldId) {
      activeTab.value = 'bill'
    }
  }
)

watch(tableToken, () => {
  init()
})

onMounted(init)

const filteredCategories = computed(() => menu.value?.categories || [])

const filteredItems = computed(() => {
  const items = menu.value?.items || []
  const q = searchQuery.value.trim().toLowerCase()
  return items.filter((it) => {
    if (selectedCatId.value && it.categoryId !== selectedCatId.value && !q) {
      return false
    }
    if (q) {
      return (
        it.name.toLowerCase().includes(q) ||
        (it.description || '').toLowerCase().includes(q) ||
        (it.categoryName || '').toLowerCase().includes(q)
      )
    }
    return true
  })
})

const groupedSections = computed(() => {
  if (searchQuery.value.trim() || selectedCatId.value) {
    const title = searchQuery.value.trim()
      ? `Search results (${filteredItems.value.length})`
      : filteredCategories.value.find((c) => c.id === selectedCatId.value)?.name || 'Menu'
    return [{ id: 'filtered', name: title, items: filteredItems.value }]
  }
  return filteredCategories.value
    .map((cat) => ({
      id: cat.id,
      name: cat.name,
      description: cat.description,
      items: (menu.value?.items || []).filter((it) => it.categoryId === cat.id),
    }))
    .filter((sec) => sec.items.length > 0)
})

const isOrderingLocked = computed(() => Boolean(bill.value && sessionState.value?.session?.status !== 'ACTIVE'))

const activeOrdersCount = computed(() => orders.value.filter((o) => o.status !== 'CANCELLED').length)
const canProceedToBill = computed(() => Boolean(!bill.value && activeOrdersCount.value > 0))

function qtyInCartForItem(menuItemId) {
  return (cart.value?.items || [])
    .filter((ci) => ci.menuItemId === menuItemId)
    .reduce((sum, ci) => sum + ci.quantity, 0)
}

async function handleStartSession(pin) {
  pinError.value = ''
  try {
    await startSession(pin)
    notify.success(`Welcome to Table ${table.value?.tableNumber}!`)
  } catch (err) {
    pinError.value = err.message || 'Unable to start session'
  }
}

async function handleRecoverSession(pin) {
  pinError.value = ''
  try {
    await recoverSession(pin)
    notify.success('Table control moved to this device.')
  } catch (err) {
    pinError.value = err.message || 'Unable to recover session'
  }
}

function openAddSheet(item) {
  if (!item.isAvailable || isOrderingLocked.value) return
  editingCartItem.value = null
  sheetItem.value = item
  sheetOpen.value = true
}

function openEditCartItem(ci) {
  const found = (menu.value?.items || []).find((m) => m.id === ci.menuItemId)
  if (!found) return
  editingCartItem.value = ci
  sheetItem.value = found
  cartOpen.value = false
  sheetOpen.value = true
}

async function handleSaveProductSheet(payload) {
  try {
    await mutateCart(payload)
    sheetOpen.value = false
    notify.success(payload.cartItemId ? 'Cart item updated' : 'Added to cart')
  } catch (err) {
    notify.error(err.message)
  }
}

async function handleCartQtyUpdate(ci, nextQty) {
  try {
    await mutateCart({
      cartItemId: ci.id,
      menuItemId: ci.menuItemId,
      quantity: Math.max(0, nextQty),
      modifierIds: ci.modifierIds || [],
      specialInstructions: ci.specialInstructions || '',
    })
  } catch (err) {
    notify.error(err.message)
  }
}

async function handleSubmitOrder() {
  try {
    const res = await submitOrder()
    cartOpen.value = false
    unsubmittedGuardOpen.value = false
    activeTab.value = 'orders'
    notify.success(`Order #${res.order.orderNumber} sent to kitchen!`)
  } catch (err) {
    notify.error(err.message)
  }
}

function startProceedToBill() {
  if (bill.value) {
    activeTab.value = 'bill'
    return
  }
  if ((cart.value?.itemCount || 0) > 0) {
    unsubmittedGuardOpen.value = true
    return
  }
  if (activeOrdersCount.value === 0) {
    notify.warning('Please place at least one order before proceeding to bill.')
    return
  }
  confirmBillOpen.value = true
}

async function handleDiscardCartAndBill() {
  try {
    await discardCart()
    unsubmittedGuardOpen.value = false
    if (activeOrdersCount.value > 0) {
      confirmBillOpen.value = true
    } else {
      notify.info('Cart cleared')
    }
  } catch (err) {
    notify.error(err.message)
  }
}

async function handleConfirmGenerateBill() {
  try {
    await generateBill()
    confirmBillOpen.value = false
    activeTab.value = 'bill'
    notify.success('Final bill generated')
  } catch (err) {
    notify.error(err.message)
  }
}

async function handleReopenMenu() {
  try {
    await reopenMenu()
    activeTab.value = 'menu'
    notify.info('Menu reopened. You can add another round!')
  } catch (err) {
    notify.error(err.message)
  }
}

async function handleSelectCash() {
  try {
    await selectCash()
    notify.info('Please show your Bill # at the cash counter.')
  } catch (err) {
    notify.error(err.message)
  }
}

async function handleSwitchOnline() {
  try {
    await switchToOnline()
    notify.info('Switched back to online payment.')
  } catch (err) {
    notify.error(err.message)
  }
}
</script>

<template>
  <!-- Loading -->
  <div v-if="loading" class="min-h-screen bg-[#FAF8F5] flex flex-col items-center justify-center p-6 text-center">
    <div class="w-12 h-12 rounded-2xl bg-[#18181B] text-amber-400 flex items-center justify-center mb-3 animate-pulse">
      <Sparkles class="w-5 h-5" />
    </div>
    <div class="text-sm font-semibold">Loading your table experience...</div>
  </div>

  <!-- Invalid QR Error -->
  <div v-else-if="errorMsg && !resolveInfo" class="min-h-screen bg-[#FAF8F5] flex items-center justify-center p-5">
    <div class="max-w-sm w-full rounded-3xl bg-white border border-zinc-200 p-6 text-center space-y-3 shadow-sm">
      <AlertTriangle class="w-10 h-10 text-amber-600 mx-auto" />
      <h1 class="text-lg font-bold">Unable to Open Table</h1>
      <p class="text-sm text-zinc-600">{{ errorMsg }}</p>
      <RouterLink
        to="/"
        class="inline-flex items-center justify-center rounded-xl bg-[#18181B] text-white text-sm font-semibold px-4 py-3 min-h-[44px] w-full"
      >
        Back to Demo Launcher
      </RouterLink>
    </div>
  </div>

  <!-- Needs PIN or Recovery -->
  <PinEntryScreen
    v-else-if="!isAuthorized && resolveInfo"
    :resolve-info="resolveInfo"
    :loading="actionLoading"
    :error-message="pinError || sessionRevokedNotice"
    @start-session="handleStartSession"
    @recover-session="handleRecoverSession"
  />

  <!-- Authorized Mobile Ordering App -->
  <div v-else class="min-h-screen bg-[#FAF8F5] text-[#18181B] pb-28">
    <!-- Top Sticky Header -->
    <header class="sticky top-0 z-30 bg-white/95 backdrop-blur border-b border-zinc-200/80">
      <div class="max-w-2xl mx-auto px-3.5 sm:px-5 pt-3 pb-2.5 space-y-2.5">
        <div class="flex items-center justify-between gap-2">
          <div class="min-w-0">
            <div class="flex items-center gap-2">
              <span class="text-sm sm:text-base font-extrabold tracking-tight truncate">
                Fruit Shop on Greams Road
              </span>
            </div>
            <div class="flex items-center gap-2 mt-0.5 flex-wrap">
              <span class="inline-flex items-center px-2 py-0.5 rounded-full bg-[#18181B] text-amber-400 text-[11px] font-bold">
                TABLE {{ table?.tableNumber }}
              </span>
              <span class="inline-flex items-center gap-1 text-[11px] font-medium text-zinc-500">
                <Smartphone class="w-3 h-3 text-emerald-600" />
                Single-device session
              </span>
            </div>
          </div>

          <ConnectionBadge :status="ws.status.value" />
        </div>

        <!-- Navigation Tabs -->
        <div class="grid grid-cols-3 gap-1.5 bg-[#FAF8F5] p-1 rounded-2xl border border-zinc-200/70">
          <button
            type="button"
            @click="activeTab = 'menu'"
            :class="[
              'rounded-xl py-2 px-2 text-xs font-bold flex items-center justify-center gap-1.5 min-h-[40px] transition',
              activeTab === 'menu' ? 'bg-[#18181B] text-white shadow-xs' : 'text-zinc-600 hover:text-zinc-950',
            ]"
          >
            <UtensilsCrossed class="w-3.5 h-3.5" />
            <span>Menu</span>
          </button>
          <button
            type="button"
            @click="activeTab = 'orders'"
            :class="[
              'rounded-xl py-2 px-2 text-xs font-bold flex items-center justify-center gap-1.5 min-h-[40px] transition',
              activeTab === 'orders' ? 'bg-[#18181B] text-white shadow-xs' : 'text-zinc-600 hover:text-zinc-950',
            ]"
          >
            <ClipboardList class="w-3.5 h-3.5" />
            <span>Orders ({{ activeOrdersCount }})</span>
          </button>
          <button
            type="button"
            @click="bill ? (activeTab = 'bill') : canProceedToBill ? startProceedToBill() : (activeTab = 'bill')"
            :class="[
              'rounded-xl py-2 px-2 text-xs font-bold flex items-center justify-center gap-1.5 min-h-[40px] transition',
              activeTab === 'bill' ? 'bg-[#18181B] text-white shadow-xs' : 'text-zinc-600 hover:text-zinc-950',
            ]"
          >
            <Receipt class="w-3.5 h-3.5" />
            <span>{{ bill ? 'Bill' : 'Checkout' }}</span>
          </button>
        </div>
      </div>

      <!-- Search + Category Rail (Menu Tab Only) -->
      <div v-if="activeTab === 'menu'" class="max-w-2xl mx-auto px-3.5 sm:px-5 pb-3 space-y-2.5">
        <div class="relative">
          <Search class="w-4 h-4 text-zinc-400 absolute left-3.5 top-1/2 -translate-y-1/2 pointer-events-none" />
          <input
            v-model="searchQuery"
            type="search"
            aria-label="Search menu items"
            placeholder="Search fresh juices, thick shakes, sandwiches..."
            class="w-full rounded-xl border border-zinc-200 bg-[#FAF8F5] pl-9 pr-3.5 py-2.5 text-sm focus:outline-none focus:ring-2 focus:ring-amber-500 min-h-[44px]"
          />
        </div>

        <div class="flex items-center gap-2 overflow-x-auto no-scrollbar pb-0.5">
          <button
            type="button"
            @click="selectedCatId = 0"
            :class="[
              'shrink-0 px-3.5 py-1.5 rounded-full text-xs font-semibold border min-h-[36px] transition',
              selectedCatId === 0
                ? 'bg-amber-500 text-zinc-950 border-amber-500'
                : 'bg-white text-zinc-700 border-zinc-200 hover:bg-zinc-50',
            ]"
          >
            All Items
          </button>
          <button
            v-for="cat in filteredCategories"
            :key="cat.id"
            type="button"
            @click="selectedCatId = cat.id"
            :class="[
              'shrink-0 px-3.5 py-1.5 rounded-full text-xs font-semibold border min-h-[36px] transition whitespace-nowrap',
              selectedCatId === cat.id
                ? 'bg-amber-500 text-zinc-950 border-amber-500'
                : 'bg-white text-zinc-700 border-zinc-200 hover:bg-zinc-50',
            ]"
          >
            {{ cat.name }}
          </button>
        </div>
      </div>
    </header>

    <!-- Main Content -->
    <main class="max-w-2xl mx-auto px-3.5 sm:px-5 py-4">
      <!-- Locked Notice when Bill is active -->
      <div
        v-if="isOrderingLocked && activeTab === 'menu'"
        class="mb-4 rounded-2xl border border-amber-300 bg-amber-50 p-3.5 text-xs text-amber-950 flex items-center justify-between gap-2"
      >
        <span>Ordering is paused while your bill is active.</span>
        <button
          type="button"
          @click="activeTab = 'bill'"
          class="font-bold underline underline-offset-2 shrink-0"
        >
          View Bill
        </button>
      </div>

      <!-- MENU TAB -->
      <div v-if="activeTab === 'menu'" class="space-y-6">
        <section v-for="sec in groupedSections" :key="sec.id" class="space-y-3">
          <div>
            <h2 class="text-base sm:text-lg font-extrabold tracking-tight">{{ sec.name }}</h2>
            <p v-if="sec.description" class="text-xs text-zinc-500">{{ sec.description }}</p>
          </div>

          <div class="grid grid-cols-1 gap-3">
            <article
              v-for="item in sec.items"
              :key="item.id"
              :class="[
                'rounded-2xl bg-white border border-zinc-200/90 p-3.5 flex items-center gap-3.5 shadow-2xs transition',
                !item.isAvailable ? 'opacity-65' : '',
              ]"
            >
              <ProductArtwork :image-url="item.imageUrl" :name="item.name" :category-name="item.categoryName" size="md" />

              <div class="flex-1 min-w-0">
                <div class="flex items-center gap-1.5">
                  <span
                    :class="[
                      'w-3.5 h-3.5 rounded-xs border flex items-center justify-center shrink-0',
                      item.isVeg ? 'border-emerald-600' : 'border-red-600',
                    ]"
                  >
                    <span :class="['w-1.5 h-1.5 rounded-full', item.isVeg ? 'bg-emerald-600' : 'bg-red-600']" />
                  </span>
                  <h3 class="text-sm sm:text-base font-bold leading-snug truncate">{{ item.name }}</h3>
                </div>

                <p class="text-xs text-zinc-500 mt-0.5 line-clamp-2 leading-relaxed">
                  {{ item.description }}
                </p>

                <div class="mt-2.5 flex items-center justify-between gap-2">
                  <div class="flex items-center gap-2.5">
                    <span class="text-sm sm:text-base font-extrabold text-zinc-900">
                      {{ formatPaise(item.pricePaise) }}
                    </span>
                    <span class="inline-flex items-center gap-1 text-[11px] text-zinc-500">
                      <Clock class="w-3 h-3" />
                      {{ item.prepTimeMinutes }}m
                    </span>
                  </div>

                  <button
                    v-if="item.isAvailable"
                    type="button"
                    :disabled="isOrderingLocked"
                    @click="openAddSheet(item)"
                    class="inline-flex items-center gap-1 rounded-xl bg-[#18181B] hover:bg-zinc-800 disabled:bg-zinc-300 text-white text-xs font-bold px-3.5 py-2 min-h-[40px] transition shrink-0"
                  >
                    <Plus class="w-3.5 h-3.5" />
                    <span>{{ qtyInCartForItem(item.id) > 0 ? `Add (${qtyInCartForItem(item.id)})` : 'Add' }}</span>
                  </button>
                  <span
                    v-else
                    class="text-[11px] font-bold px-2.5 py-1 rounded-lg bg-zinc-100 text-zinc-500 border border-zinc-200"
                  >
                    Out of Stock
                  </span>
                </div>
              </div>
            </article>
          </div>
        </section>
      </div>

      <!-- ORDERS TAB -->
      <div v-else-if="activeTab === 'orders'" class="space-y-4">
        <div class="flex items-center justify-between gap-2">
          <div>
            <h2 class="text-lg font-bold">Your Orders</h2>
            <p class="text-xs text-zinc-500">Orders sent to kitchen for Table {{ table?.tableNumber }}</p>
          </div>
          <button
            v-if="canProceedToBill"
            type="button"
            @click="startProceedToBill"
            class="rounded-xl bg-[#18181B] text-white text-xs font-bold px-3.5 py-2.5 min-h-[44px]"
          >
            Proceed to Bill
          </button>
        </div>

        <OrderTracker :orders="orders" :table-number="table?.tableNumber || 1" />
      </div>

      <!-- BILL & PAYMENT TAB -->
      <div v-else-if="activeTab === 'bill'">
        <BillPaymentView
          v-if="bill"
          :bill="bill"
          :table-number="table?.tableNumber || 1"
          :branch-name="branch?.name"
          :loading="actionLoading"
          :on-pay-online="payOnline"
          :on-select-cash="handleSelectCash"
          :on-switch-online="handleSwitchOnline"
          :on-reopen-menu="handleReopenMenu"
        />
        <div v-else class="rounded-3xl bg-white border border-zinc-200 p-8 text-center space-y-3">
          <Receipt class="w-10 h-10 text-zinc-400 mx-auto" />
          <div class="text-sm font-bold">
            {{ activeOrdersCount > 0 ? 'Finished eating? Generate your final bill' : 'No orders placed yet' }}
          </div>
          <button
            v-if="canProceedToBill"
            type="button"
            @click="startProceedToBill"
            class="rounded-xl bg-[#18181B] text-white text-sm font-semibold px-5 py-3 min-h-[44px]"
          >
            Proceed to Bill
          </button>
          <button
            v-else
            type="button"
            @click="activeTab = 'menu'"
            class="rounded-xl bg-[#18181B] text-white text-sm font-semibold px-5 py-3 min-h-[44px]"
          >
            Browse Menu
          </button>
        </div>
      </div>
    </main>

    <!-- Fixed Mobile Bottom Cart / Bill Summary Bar -->
    <div
      v-if="(cart.itemCount > 0 || (canProceedToBill && activeTab !== 'bill')) && !isOrderingLocked"
      class="fixed bottom-0 inset-x-0 z-40 px-3 sm:px-5 pb-safe pointer-events-none"
    >
      <div class="max-w-2xl mx-auto pointer-events-auto flex items-center gap-2">
        <button
          v-if="cart.itemCount > 0"
          type="button"
          @click="cartOpen = true"
          class="flex-1 rounded-2xl bg-[#18181B] text-white px-4 py-3.5 shadow-xl flex items-center justify-between min-h-[52px]"
        >
          <div class="flex items-center gap-2.5">
            <div class="w-8 h-8 rounded-xl bg-amber-500 text-zinc-950 flex items-center justify-center font-bold text-xs">
              {{ cart.itemCount }}
            </div>
            <div class="text-left">
              <div class="text-xs text-zinc-300">
                {{ cart.itemCount }} {{ cart.itemCount === 1 ? 'Item' : 'Items' }} · {{ formatPaise(cart.subtotalPaise) }}
              </div>
              <div class="text-sm font-bold">View Cart &amp; Place Order</div>
            </div>
          </div>
          <ShoppingBag class="w-5 h-5 text-amber-400 shrink-0" />
        </button>

        <button
          v-if="canProceedToBill"
          type="button"
          @click="startProceedToBill"
          :class="[
            'rounded-2xl font-bold text-xs sm:text-sm px-4 py-3.5 shadow-xl min-h-[52px] border transition',
            cart.itemCount > 0
              ? 'bg-white text-zinc-900 border-zinc-300 hover:bg-zinc-50'
              : 'w-full bg-[#10B981] hover:bg-emerald-600 text-white border-emerald-600 flex items-center justify-center gap-2',
          ]"
        >
          <Receipt class="w-4 h-4 shrink-0" />
          <span>Proceed to Bill</span>
        </button>
      </div>
    </div>

    <!-- Product Customisation Bottom Sheet -->
    <ProductSheet
      :open="sheetOpen"
      :item="sheetItem"
      :editing-cart-item="editingCartItem"
      :saving="actionLoading"
      @close="sheetOpen = false"
      @save="handleSaveProductSheet"
    />

    <!-- Cart Drawer -->
    <CartSheet
      :open="cartOpen"
      :cart="cart"
      :loading="actionLoading"
      @close="cartOpen = false"
      @update-qty="handleCartQtyUpdate"
      @edit-item="openEditCartItem"
      @submit-order="handleSubmitOrder"
    />

    <!-- Unsubmitted Cart Guard Modal -->
    <div
      v-if="unsubmittedGuardOpen"
      class="fixed inset-0 z-50 flex items-end sm:items-center justify-center bg-black/50"
      @click.self="unsubmittedGuardOpen = false"
    >
      <div class="w-full sm:max-w-md bg-white rounded-t-3xl sm:rounded-3xl p-5 sm:p-6 space-y-4 pb-safe">
        <h3 class="text-lg font-bold">
          You have {{ cart.itemCount }} unsubmitted {{ cart.itemCount === 1 ? 'item' : 'items' }} in your cart.
        </h3>
        <p class="text-sm text-zinc-600">
          Submit them to the kitchen or discard them before generating the final bill.
        </p>
        <div class="space-y-2.5">
          <button
            type="button"
            :disabled="actionLoading"
            @click="handleSubmitOrder"
            class="w-full rounded-xl bg-[#10B981] hover:bg-emerald-600 text-white font-bold text-sm py-3.5 min-h-[48px]"
          >
            Submit Cart to Kitchen First
          </button>
          <button
            type="button"
            :disabled="actionLoading"
            @click="handleDiscardCartAndBill"
            class="w-full rounded-xl bg-red-50 hover:bg-red-100 text-red-700 font-bold text-sm py-3.5 min-h-[48px] border border-red-200"
          >
            Discard Cart Items
          </button>
          <button
            type="button"
            @click="unsubmittedGuardOpen = false"
            class="w-full rounded-xl bg-zinc-100 hover:bg-zinc-200 text-zinc-700 font-semibold text-sm py-3 min-h-[44px]"
          >
            Back to Menu
          </button>
        </div>
      </div>
    </div>

    <!-- Confirm Bill Generation Modal -->
    <div
      v-if="confirmBillOpen"
      class="fixed inset-0 z-50 flex items-end sm:items-center justify-center bg-black/50"
      @click.self="confirmBillOpen = false"
    >
      <div class="w-full sm:max-w-md bg-white rounded-t-3xl sm:rounded-3xl p-5 sm:p-6 space-y-4 pb-safe">
        <h3 class="text-lg font-bold">
          Are you sure you want to generate the final bill for Table {{ table?.tableNumber }}?
        </h3>
        <p class="text-sm text-zinc-600">
          New orders will pause while your bill is being prepared. All {{ activeOrdersCount }} submitted round(s) will be consolidated into one bill.
        </p>
        <div class="flex gap-2.5">
          <button
            type="button"
            @click="confirmBillOpen = false"
            class="flex-1 rounded-xl border border-zinc-200 bg-white text-zinc-700 font-semibold text-sm py-3.5 min-h-[48px]"
          >
            Cancel
          </button>
          <button
            type="button"
            :disabled="actionLoading"
            @click="handleConfirmGenerateBill"
            class="flex-1 rounded-xl bg-[#18181B] hover:bg-zinc-800 text-white font-bold text-sm py-3.5 min-h-[48px]"
          >
            {{ actionLoading ? 'Generating...' : 'Generate Bill' }}
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
