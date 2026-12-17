<script setup>
import { computed, onMounted, onUnmounted, ref } from 'vue'
import {
  Store,
  UtensilsCrossed,
  TrendingUp,
  RefreshCw,
  ArrowLeft,
  LogOut,
  Clock,
  AlertTriangle,
  PlusCircle,
  LayoutGrid,
} from 'lucide-vue-next'
import { api } from '@/api/client'
import StaffAuthGate from '@/components/common/StaffAuthGate.vue'
import ConnectionBadge from '@/components/common/ConnectionBadge.vue'
import TableDetailDrawer from '@/components/counter/TableDetailDrawer.vue'
import WalkInOrderModal from '@/components/counter/WalkInOrderModal.vue'
import AdminMenuPanel from '@/components/admin/AdminMenuPanel.vue'
import { useCashierFloor } from '@/composables/useCashierFloor'
import { useWebSocket } from '@/composables/useWebSocket'
import { useNotifications } from '@/composables/useNotifications'
import { formatElapsed, formatPaise } from '@/utils/format'

const notify = useNotifications()
const {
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
} = useCashierFloor()

const activeTab = ref('tables') // tables | menu | sales
const currentUser = ref(null)
const activeTableId = ref(0)
const drawerOpen = ref(false)
const walkinTable = ref(null)
const nowMs = ref(Date.now())
let timer = null

// Menu & Sales state
const menuData = ref({ categories: [], items: [], modifierGroups: [], branch: null })
const salesDate = ref('')
const overviewData = ref(null)
const salesRevenue = ref(null)

const isManagerOrAdmin = computed(() => ['ADMIN', 'MANAGER'].includes(currentUser.value?.role || ''))

const ws = useWebSocket('cashier', {
  onEvent: async (msg) => {
    await refreshActiveView().catch(() => {})
    if (drawerOpen.value && activeTableId.value) {
      await fetchTableDetail(activeTableId.value).catch(() => {})
    }
    if (msg?.eventType === 'CASH_AWAITING') {
      notify.warning(`Table ${msg.payload.tableNumber}: Customer paying cash (${formatPaise(msg.payload.grandTotalPaise)})`)
    } else if (msg?.eventType === 'PAYMENT_SUCCEEDED') {
      notify.success(`Bill #${msg.payload.billNumber} settled — Table is now AVAILABLE`)
    }
  },
  onReconnect: () => {
    refreshActiveView().catch(() => {})
  },
})

onMounted(() => {
  timer = setInterval(() => {
    nowMs.value = Date.now()
  }, 15000)
})

onUnmounted(() => {
  clearInterval(timer)
})

async function loadMenu() {
  if (isManagerOrAdmin.value) {
    menuData.value = await api.getAdminMenu()
  } else {
    menuData.value = await api.getCounterMenu()
  }
}

async function loadSales() {
  if (isManagerOrAdmin.value) {
    const ov = await api.getAdminOverview(salesDate.value)
    overviewData.value = ov
    salesRevenue.value = ov?.revenue || null
    if (ov?.revenue?.date && !salesDate.value) {
      salesDate.value = ov.revenue.date
    }
  } else {
    const rev = await api.getCounterRevenue(salesDate.value)
    salesRevenue.value = rev
    overviewData.value = null
    if (rev?.date && !salesDate.value) {
      salesDate.value = rev.date
    }
  }
}

async function refreshActiveView() {
  await fetchFloor()
  if (activeTab.value === 'menu') {
    await loadMenu()
  } else if (activeTab.value === 'sales') {
    await loadSales()
  }
}

async function switchTab(tabId) {
  activeTab.value = tabId
  try {
    if (tabId === 'menu') {
      await loadMenu()
    } else if (tabId === 'sales') {
      await loadSales()
    } else {
      await fetchFloor()
    }
  } catch (err) {
    notify.error(err.message)
  }
}

async function onAuthenticated(user) {
  currentUser.value = user
  await refreshActiveView().catch((err) => notify.error(err.message))
  ws.connect()
}

async function openTable(tblSummary) {
  activeTableId.value = tblSummary.table.id
  drawerOpen.value = true
  await fetchTableDetail(tblSummary.table.id).catch((err) => notify.error(err.message))
}

async function handleServe(orderId) {
  try {
    await serveOrder(orderId, drawerOpen.value ? activeTableId.value : 0)
    notify.success('Order marked SERVED')
  } catch (err) {
    notify.error(err.message)
  }
}

async function handleConfirmCash(billId) {
  try {
    await confirmCash(billId, activeTableId.value)
    notify.success('Cash payment confirmed!')
  } catch (err) {
    notify.error(err.message)
  }
}

async function handleClosePaid(tableId) {
  try {
    await closePaidToCleaning(tableId)
    notify.info('Session closed. Table marked Needs Cleaning.')
  } catch (err) {
    notify.error(err.message)
  }
}

async function handleMarkReady(tableId) {
  try {
    await markTableAvailable(tableId)
    notify.success('Table confirmed clean & AVAILABLE.')
  } catch (err) {
    notify.error(err.message)
  }
}

async function handleForceClose(tableId, reason) {
  try {
    await forceCloseTable(tableId, reason)
    notify.warning('Session force-closed.')
  } catch (err) {
    notify.error(err.message)
  }
}

function cardTheme(status) {
  if (status === 'AVAILABLE') {
    return {
      card: 'border-emerald-300 bg-emerald-50/60 hover:border-emerald-500',
      badge: 'bg-emerald-600 text-white',
      label: 'AVAILABLE',
    }
  }
  return {
    card: 'border-sky-300 bg-sky-50/70 hover:border-sky-500',
    badge: 'bg-sky-600 text-white',
    label: 'OCCUPIED',
  }
}

function orderBreakdownText(t) {
  if (t.activeOrders > 0) {
    return `${t.activeOrders} Order(s) in session`
  }
  return ''
}
</script>

<template>
  <StaffAuthGate
    :allowed-roles="['ADMIN', 'MANAGER', 'CASHIER', 'WAITER']"
    title="Counter & Store Management"
    preferred-username="admin"
    @authenticated="onAuthenticated"
    @logged-out="ws.disconnect()"
  >
    <template #default="{ user, logout }">
      <div class="min-h-screen bg-[#FAF8F5] text-[#18181B]">
        <!-- Clean Minimal Header -->
        <header class="sticky top-0 z-30 bg-white border-b border-zinc-200 px-4 sm:px-6 py-3">
          <div class="max-w-6xl mx-auto flex flex-wrap items-center justify-between gap-3">
            <div class="flex items-center gap-3">
              <RouterLink
                to="/"
                class="p-2 rounded-xl border border-zinc-200 hover:bg-zinc-50 min-w-[42px] min-h-[42px] flex items-center justify-center"
                aria-label="Back to launcher"
              >
                <ArrowLeft class="w-4 h-4" />
              </RouterLink>
              <div class="flex items-center gap-2.5">
                <div class="w-10 h-10 rounded-xl bg-[#18181B] text-amber-400 flex items-center justify-center shrink-0">
                  <Store class="w-5 h-5" />
                </div>
                <div>
                  <h1 class="text-base sm:text-lg font-extrabold leading-none">Counter &amp; Store</h1>
                  <div class="text-xs text-zinc-500 mt-1">{{ user.fullName }}</div>
                </div>
              </div>
            </div>

            <!-- 3 Simple Tabs -->
            <div class="inline-flex bg-[#FAF8F5] p-1 rounded-2xl border border-zinc-200 gap-1">
              <button
                type="button"
                @click="switchTab('tables')"
                :class="[
                  'inline-flex items-center gap-1.5 rounded-xl px-4 py-2 text-xs font-bold min-h-[38px] transition',
                  activeTab === 'tables' ? 'bg-[#18181B] text-white' : 'text-zinc-600 hover:text-zinc-950',
                ]"
              >
                <LayoutGrid class="w-3.5 h-3.5" />
                <span>Tables</span>
              </button>
              <button
                type="button"
                @click="switchTab('menu')"
                :class="[
                  'inline-flex items-center gap-1.5 rounded-xl px-4 py-2 text-xs font-bold min-h-[38px] transition',
                  activeTab === 'menu' ? 'bg-[#18181B] text-white' : 'text-zinc-600 hover:text-zinc-950',
                ]"
              >
                <UtensilsCrossed class="w-3.5 h-3.5" />
                <span>Menu</span>
              </button>
              <button
                type="button"
                @click="switchTab('sales')"
                :class="[
                  'inline-flex items-center gap-1.5 rounded-xl px-4 py-2 text-xs font-bold min-h-[38px] transition',
                  activeTab === 'sales' ? 'bg-[#18181B] text-white' : 'text-zinc-600 hover:text-zinc-950',
                ]"
              >
                <TrendingUp class="w-3.5 h-3.5" />
                <span>Sales</span>
              </button>
            </div>

            <div class="flex items-center gap-2">
              <ConnectionBadge :status="ws.status.value" />

              <div class="hidden sm:flex items-center gap-1.5 rounded-xl bg-[#18181B] text-white px-3 py-2 text-xs font-bold">
                <span class="text-zinc-400 font-medium">Today:</span>
                <span class="text-amber-400">{{ formatPaise(revenue?.netRevenuePaise || 0) }}</span>
              </div>

              <button
                type="button"
                @click="refreshActiveView()"
                aria-label="Refresh"
                class="p-2.5 rounded-xl border border-zinc-200 bg-white hover:bg-zinc-50 min-w-[40px] min-h-[40px] flex items-center justify-center"
              >
                <RefreshCw :class="['w-4 h-4', loading ? 'animate-spin' : '']" />
              </button>

              <button
                type="button"
                @click="logout"
                aria-label="Sign out"
                class="p-2.5 rounded-xl border border-zinc-200 bg-white hover:bg-red-50 text-zinc-700 hover:text-red-700 min-w-[40px] min-h-[40px] flex items-center justify-center"
              >
                <LogOut class="w-4 h-4" />
              </button>
            </div>
          </div>
        </header>

        <main class="max-w-6xl mx-auto px-4 sm:px-6 py-6 space-y-6">
          <!-- TAB 1: TABLES (FLOOR) -->
          <template v-if="activeTab === 'tables'">
            <!-- Live Floor Grid -->
            <section>
              <div class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-4">
                <div
                  v-for="t in tables"
                  :key="t.table.id"
                  @click="openTable(t)"
                  role="button"
                  tabindex="0"
                  @keyup.enter="openTable(t)"
                  :class="[
                    'rounded-3xl border-2 p-5 cursor-pointer transition flex flex-col justify-between min-h-[200px] shadow-xs',
                    cardTheme(t.floorStatus).card,
                  ]"
                >
                  <div>
                    <div class="flex items-start justify-between gap-2">
                      <div>
                        <div class="text-xl font-black tracking-tight">Table {{ t.table.tableNumber }}</div>
                        <div class="text-xs text-zinc-600 font-medium">{{ t.table.label }}</div>
                      </div>
                      <span :class="['text-[11px] font-extrabold px-2.5 py-1 rounded-full whitespace-nowrap', cardTheme(t.floorStatus).badge]">
                        {{ cardTheme(t.floorStatus).label }}
                      </span>
                    </div>

                    <div v-if="t.isAbandoned" class="mt-2.5 inline-flex items-center gap-1 text-xs font-bold text-red-700 bg-red-100 px-2.5 py-1 rounded-lg">
                      <AlertTriangle class="w-3.5 h-3.5" />
                      Inactive session
                    </div>

                    <div v-if="t.session" class="mt-4 space-y-1.5 text-xs text-zinc-700">
                      <div v-if="t.bill?.status === 'AWAITING_CASH'" class="inline-block font-bold text-amber-900 bg-amber-100 border border-amber-300 px-2.5 py-1 rounded-lg">
                        Cash Counter Payment Pending
                      </div>
                      <div v-if="orderBreakdownText(t)" class="font-bold text-zinc-900">
                        {{ orderBreakdownText(t) }}
                      </div>
                      <div v-else class="text-zinc-600">
                        Session active · {{ t.cartItemCount }} item(s) in cart
                      </div>
                      <div v-if="t.lastActivityAt" class="inline-flex items-center gap-1 text-zinc-500">
                        <Clock class="w-3 h-3" />
                        {{ formatElapsed(t.lastActivityAt, nowMs) }} ago
                      </div>
                    </div>

                    <div v-else class="mt-4 text-xs text-emerald-800 font-medium">
                      Ready for QR scan or walk-in
                    </div>
                  </div>

                  <div class="mt-4 pt-3 border-t border-black/10 flex items-center justify-between gap-2">
                    <div v-if="t.bill">
                      <div class="text-[11px] text-zinc-600 font-semibold">Bill #{{ t.bill.billNumber }}</div>
                      <div class="text-base font-extrabold text-zinc-950">{{ formatPaise(t.bill.grandTotalPaise) }}</div>
                    </div>
                    <div v-else class="text-xs font-semibold text-zinc-500">
                      {{ t.activeOrders > 0 ? `${t.activeOrders} Order(s)` : 'No active bill' }}
                    </div>

                    <button
                      v-if="t.floorStatus === 'AVAILABLE'"
                      type="button"
                      @click.stop="walkinTable = t.table"
                      class="inline-flex items-center gap-1 rounded-xl bg-[#18181B] text-white text-xs font-bold px-3 py-2 min-h-[38px]"
                    >
                      <PlusCircle class="w-3.5 h-3.5" />
                      Walk-In
                    </button>
                    <span v-else class="text-xs font-bold underline underline-offset-2 text-zinc-800">
                      Manage →
                    </span>
                  </div>
                </div>
              </div>
            </section>
          </template>

          <!-- TAB 2: MENU -->
          <AdminMenuPanel
            v-else-if="activeTab === 'menu'"
            :menu="menuData"
            :can-edit-menu="isManagerOrAdmin"
            @refresh="loadMenu"
          />

          <!-- TAB 3: SALES (MINIMAL) -->
          <section v-else-if="activeTab === 'sales'" class="space-y-4">
            <div class="flex flex-wrap items-center justify-between gap-3">
              <h2 class="text-lg font-bold">Daily Sales</h2>
              <input
                v-model="salesDate"
                type="date"
                @change="loadSales"
                aria-label="Sales date"
                class="rounded-xl border border-zinc-200 bg-white px-3 py-2 text-xs font-semibold min-h-[40px]"
              />
            </div>

            <div v-if="salesRevenue" class="grid grid-cols-1 md:grid-cols-3 gap-4">
              <!-- Net Sales -->
              <div class="rounded-3xl bg-[#18181B] text-white p-6 flex flex-col justify-between">
                <div class="text-xs uppercase tracking-wider text-zinc-400">Net Settled Sales</div>
                <div class="text-3xl font-extrabold text-amber-400 my-3">
                  {{ formatPaise(salesRevenue.netRevenuePaise) }}
                </div>
                <div class="text-xs text-zinc-400">{{ salesRevenue.date }}</div>
              </div>

              <!-- Payment Split -->
              <div class="rounded-3xl bg-white border border-zinc-200 p-6 space-y-3">
                <div class="text-xs font-bold uppercase tracking-wider text-zinc-500">Payment Split</div>
                <div class="rounded-2xl bg-emerald-50 border border-emerald-200 p-3.5 flex justify-between items-center text-sm">
                  <span class="font-semibold text-emerald-900">Online (UPI/Card)</span>
                  <span class="font-extrabold text-emerald-900">{{ formatPaise(salesRevenue.onlineDemoTotalPaise) }}</span>
                </div>
                <div class="rounded-2xl bg-amber-50 border border-amber-200 p-3.5 flex justify-between items-center text-sm">
                  <span class="font-semibold text-amber-900">Cash</span>
                  <span class="font-extrabold text-amber-900">{{ formatPaise(salesRevenue.cashTotalPaise) }}</span>
                </div>
              </div>

              <!-- Popular Items (Manager/Admin) -->
              <div class="rounded-3xl bg-white border border-zinc-200 p-6 space-y-3">
                <div class="text-xs font-bold uppercase tracking-wider text-zinc-500">Popular Items</div>
                <div v-if="!overviewData?.topProducts?.length" class="text-xs text-zinc-500 py-4">
                  No item sales recorded for this date yet.
                </div>
                <div v-else class="divide-y divide-zinc-100 text-sm">
                  <div v-for="tp in overviewData.topProducts" :key="tp.name" class="py-2 flex justify-between items-center gap-2">
                    <span class="font-medium truncate">{{ tp.name }}</span>
                    <span class="text-xs font-bold whitespace-nowrap">{{ tp.quantity }} × · {{ formatPaise(tp.totalPaise) }}</span>
                  </div>
                </div>
              </div>
            </div>
          </section>
        </main>

        <TableDetailDrawer
          :open="drawerOpen"
          :detail="selectedTableDetail"
          :loading="detailLoading"
          :user-role="user.role"
          @close="drawerOpen = false"
          @refresh="refreshActiveView(); fetchTableDetail(activeTableId)"
          @serve-order="handleServe"
          @confirm-cash="handleConfirmCash"
          @close-paid="handleClosePaid"
          @mark-ready="handleMarkReady"
          @force-close="handleForceClose"
          @open-walkin="(tbl) => (walkinTable = tbl)"
        />

        <WalkInOrderModal
          :open="Boolean(walkinTable)"
          :table="walkinTable"
          @close="walkinTable = null"
          @submitted="refreshActiveView(); drawerOpen && activeTableId && fetchTableDetail(activeTableId)"
        />
      </div>
    </template>
  </StaffAuthGate>
</template>
