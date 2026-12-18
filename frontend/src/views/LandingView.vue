<script setup>
import { onMounted, ref } from 'vue'
import {
  ArrowUpRight,
  ChefHat,
  Store,
  QrCode,
  CheckCircle2,
  AlertTriangle,
  ExternalLink,
  RefreshCw,
  ShieldAlert,
  Sparkles,
} from 'lucide-vue-next'
import { api } from '@/api/client'
import QrCodeBox from '@/components/common/QrCodeBox.vue'

const loading = ref(true)
const backendUp = ref(false)
const dbReady = ref(false)
const connectionWarning = ref('')
const demoConfig = ref(null)
const tableAccentClasses = ['bg-[#f4b942]', 'bg-[#79a866]', 'bg-[#ec8564]']

async function loadDemo() {
  loading.value = true
  connectionWarning.value = ''
  try {
    await api.getHealth()
    backendUp.value = true
    try {
      await api.getReady()
      dbReady.value = true
    } catch {
      dbReady.value = false
    }
    demoConfig.value = await api.getDemoConfig()
  } catch (err) {
    backendUp.value = false
    dbReady.value = false
    connectionWarning.value = err.message || 'Cannot connect to backend at localhost:8080'
  } finally {
    loading.value = false
  }
}

function tableLink(tbl) {
  return `/t/${tbl.qrToken}`
}

function qrTargetUrl(tbl) {
  if (typeof window !== 'undefined') {
    return `${window.location.origin}/t/${tbl.qrToken}`
  }
  return tbl.customerUrl
}

const floorPillClass = (st) => {
  return st === 'AVAILABLE'
    ? 'bg-emerald-100 text-emerald-800 border-emerald-200'
    : 'bg-orange-100 text-orange-900 border-orange-200'
}

onMounted(loadDemo)
</script>

<template>
  <div class="min-h-screen bg-[#fffaf0] text-[#173b30]">
    <header class="sticky top-0 z-30 border-b border-[#e9e3d5] bg-[#fffaf0]/95 backdrop-blur-xl">
      <div class="mx-auto flex max-w-7xl flex-col gap-3 px-4 py-3 sm:flex-row sm:items-center sm:justify-between sm:px-6 lg:px-8">
        <div class="flex items-center gap-3">
          <div class="flex h-11 w-11 shrink-0 items-center justify-center rounded-2xl bg-[#1d513d] text-[#ffd166] shadow-lg shadow-emerald-950/10">
            <Sparkles class="w-5 h-5" />
          </div>
          <div class="min-w-0">
            <div class="flex items-center gap-2">
              <h1 class="truncate text-base font-extrabold tracking-tight sm:text-xl">Fruit Shop on Greams Road</h1>
              <span class="hidden rounded-full bg-[#fff0c2] px-2.5 py-1 text-[10px] font-bold uppercase tracking-wider text-[#875317] sm:inline-flex">
                Chennai · Demo
              </span>
            </div>
            <p class="mt-0.5 hidden text-xs text-[#718078] sm:block">
              QR ordering · Kitchen · Counter · Restaurant admin
            </p>
          </div>
        </div>

        <div class="flex flex-wrap items-center gap-2 sm:justify-end">
          <div
            :class="[
              'inline-flex min-h-9 items-center gap-2 rounded-full border px-3 py-1.5 text-[11px] font-bold sm:text-xs',
              backendUp && dbReady
                ? 'border-emerald-200 bg-emerald-50 text-emerald-800'
                : 'border-orange-200 bg-orange-50 text-orange-900',
            ]"
          >
            <CheckCircle2 v-if="backendUp && dbReady" class="w-3.5 h-3.5 text-emerald-600" />
            <AlertTriangle v-else class="w-3.5 h-3.5 text-orange-600" />
            <span>
              {{ backendUp && dbReady ? 'Backend & PostgreSQL Connected' : backendUp ? 'Database Unavailable' : 'Backend Offline' }}
            </span>
          </div>
          <button
            type="button"
            @click="loadDemo"
            class="inline-flex min-h-9 items-center gap-1.5 rounded-full border border-[#e4ddce] bg-white px-3 py-1.5 text-xs font-semibold text-[#355246] transition hover:border-[#1d513d] hover:bg-[#f4f7ed]"
            aria-label="Refresh demo status"
          >
            <RefreshCw :class="['w-3.5 h-3.5', loading ? 'animate-spin' : '']" />
            Refresh
          </button>
        </div>
      </div>
    </header>

    <main class="mx-auto max-w-7xl space-y-7 px-4 py-5 sm:space-y-9 sm:px-6 sm:py-9 lg:px-8">
      <div
        v-if="connectionWarning"
        class="flex items-start gap-3 rounded-2xl border border-orange-200 bg-orange-50 p-4 text-orange-950 sm:p-5"
      >
        <ShieldAlert class="mt-0.5 h-5 w-5 shrink-0 text-orange-700" />
        <div class="text-sm">
          <div class="font-bold">Backend Connection Required</div>
          <p class="mt-0.5 leading-relaxed text-orange-900">
            {{ connectionWarning }}. Ensure PostgreSQL is running and start the Go backend with
            <code class="rounded bg-orange-100 px-1.5 py-0.5 font-mono text-xs">cd backend && go run .</code>.
          </p>
        </div>
      </div>

      <section class="grid items-stretch gap-5 lg:grid-cols-12 lg:gap-6">
        <div class="relative isolate flex min-h-[390px] flex-col justify-between overflow-hidden rounded-[2rem] bg-gradient-to-br from-[#174a38] via-[#1d513d] to-[#10372d] p-6 text-[#fffaf0] shadow-xl shadow-emerald-950/10 sm:p-9 lg:col-span-7">
          <div class="pointer-events-none absolute -right-24 -top-24 -z-10 h-80 w-80 rounded-full bg-[#ffc857]/20 blur-3xl" />
          <div class="pointer-events-none absolute -bottom-36 -left-20 -z-10 h-80 w-80 rounded-full bg-[#ff7b54]/15 blur-3xl" />
          <div>
            <span class="inline-flex items-center gap-2 rounded-full border border-white/15 bg-white/10 px-3 py-1.5 text-[10px] font-bold uppercase tracking-[0.18em] text-[#ffe08a] sm:text-xs">
              <QrCode class="h-3.5 w-3.5" />
              A fresh take on service
            </span>
            <h2 class="mt-6 max-w-xl text-4xl font-black leading-[1.05] tracking-tight sm:mt-8 sm:text-5xl">
              Good fruit.<br />
              <span class="text-[#ffd166]">Great moments.</span>
            </h2>
            <p class="mt-4 max-w-xl text-sm leading-6 text-emerald-50/85 sm:text-base sm:leading-7">
              A little sunshine in every order. Explore the table menu, follow the kitchen, and see the whole
              Greams Road experience come together in real time.
            </p>
            <div class="mt-6 flex flex-wrap gap-2">
              <span class="rounded-full bg-white/10 px-3 py-1.5 text-xs font-semibold text-white/90">Scan to order</span>
              <span class="rounded-full bg-white/10 px-3 py-1.5 text-xs font-semibold text-white/90">Fresh from the kitchen</span>
              <span class="rounded-full bg-white/10 px-3 py-1.5 text-xs font-semibold text-white/90">Easy checkout</span>
            </div>
          </div>

          <div class="mt-8 grid grid-cols-2 gap-3 border-t border-white/15 pt-5">
            <div class="rounded-2xl border border-white/10 bg-white/[0.08] p-3.5 sm:p-4">
              <div class="text-[11px] font-semibold text-emerald-100/70 sm:text-xs">Demo Payment PIN</div>
              <div class="mt-1 text-lg font-extrabold tracking-[0.2em] text-[#ffd166]">
                {{ demoConfig?.demoPaymentPin || '1101' }}
              </div>
              <div class="mt-1 text-[10px] text-emerald-100/60 sm:text-[11px]">Simulated gateway only</div>
            </div>
            <div class="rounded-2xl border border-white/10 bg-white/[0.08] p-3.5 sm:p-4">
              <div class="text-[11px] font-semibold text-emerald-100/70 sm:text-xs">Active Outlet</div>
              <div class="mt-1 truncate text-sm font-bold text-white">
                {{ demoConfig?.branch?.name || 'Greams Road Flagship' }}
              </div>
              <div class="mt-1 text-[10px] text-emerald-100/60 sm:text-[11px]">GST 5% · INR (₹)</div>
            </div>
          </div>
        </div>

        <div class="grid gap-4 sm:grid-cols-2 lg:col-span-5 lg:grid-cols-1">
          <RouterLink
            to="/kitchen"
            class="group flex min-h-[190px] flex-col justify-between rounded-[1.75rem] border border-[#f1d59c] bg-gradient-to-br from-[#fff2cd] to-[#ffe1aa] p-5 transition duration-200 hover:-translate-y-1 hover:shadow-xl hover:shadow-orange-900/10 sm:p-6"
          >
            <div class="flex items-start justify-between gap-3">
              <div class="flex h-11 w-11 items-center justify-center rounded-2xl bg-[#f9c65a] text-[#75451b]">
                <ChefHat class="h-5 w-5" />
              </div>
              <ArrowUpRight class="h-5 w-5 text-[#95631e] transition-transform group-hover:translate-x-1 group-hover:-translate-y-1" />
            </div>
            <div class="mt-5">
              <h3 class="text-lg font-extrabold text-[#49391c]">Kitchen Display</h3>
              <p class="mt-1.5 text-sm leading-relaxed text-[#74613c]">
                Live KDS tickets, modifiers, timers, sound alerts, and one-tap preparation updates.
              </p>
            </div>
          </RouterLink>

          <RouterLink
            to="/counter"
            class="group flex min-h-[190px] flex-col justify-between rounded-[1.75rem] border border-[#cfe4c6] bg-gradient-to-br from-[#edf6df] to-[#dcebd0] p-5 transition duration-200 hover:-translate-y-1 hover:shadow-xl hover:shadow-emerald-900/10 sm:p-6"
          >
            <div class="flex items-start justify-between gap-3">
              <div class="flex h-11 w-11 items-center justify-center rounded-2xl bg-[#c4dfad] text-[#315c35]">
                <Store class="h-5 w-5" />
              </div>
              <ArrowUpRight class="h-5 w-5 text-[#537849] transition-transform group-hover:translate-x-1 group-hover:-translate-y-1" />
            </div>
            <div class="mt-5">
              <h3 class="text-lg font-extrabold text-[#294a32]">Counter &amp; Store</h3>
              <p class="mt-1.5 text-sm leading-relaxed text-[#536c54]">
                Tables, walk-in orders, cash collection, menu availability &amp; prices, and today's sales.
              </p>
            </div>
          </RouterLink>
        </div>
      </section>

      <section class="pb-6 sm:pb-10">
        <div class="mb-5 flex flex-col gap-2 sm:mb-6 sm:flex-row sm:items-end sm:justify-between">
          <div>
            <span class="text-[11px] font-extrabold uppercase tracking-[0.18em] text-[#bb6b30]">Pick a table, start fresh</span>
            <h2 class="mt-1 text-2xl font-black tracking-tight text-[#173b30] sm:text-3xl">Scan. Sip. Enjoy.</h2>
            <p class="mt-2 max-w-2xl text-sm leading-relaxed text-[#718078]">
              Choose a table to open its menu. Each QR code is linked to a secure table token and demo PIN.
            </p>
          </div>
          <span class="inline-flex w-fit items-center gap-2 rounded-full bg-[#f3ead4] px-3 py-1.5 text-xs font-bold text-[#705c38]">
            <Sparkles class="h-3.5 w-3.5 text-[#ca812e]" />
            Made for good days
          </span>
        </div>

        <div v-if="loading" class="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3">
          <div v-for="n in 3" :key="n" class="h-[410px] animate-pulse rounded-[1.75rem] border border-[#eee5d4] bg-white" />
        </div>

        <div v-else-if="demoConfig?.tables?.length" class="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3">
          <div
            v-for="(tbl, index) in demoConfig.tables"
            :key="tbl.id"
            class="group relative flex flex-col items-center overflow-hidden rounded-[1.75rem] border border-[#eee5d4] bg-white p-5 text-center shadow-sm transition duration-200 hover:-translate-y-1 hover:border-[#d3bf91] hover:shadow-xl hover:shadow-amber-950/5 sm:p-6"
          >
            <div :class="['absolute inset-x-0 top-0 h-1.5', tableAccentClasses[index % tableAccentClasses.length]]" />
            <div class="mb-5 flex w-full items-center justify-between gap-2">
              <div class="text-left">
                <div class="text-base font-extrabold text-[#244737]">{{ tbl.label }}</div>
                <div class="mt-0.5 text-xs text-[#819087]">Table {{ tbl.tableNumber }} · Seats {{ tbl.capacity }}</div>
              </div>
              <span :class="['rounded-full border px-2.5 py-1 text-[10px] font-extrabold uppercase tracking-wide', floorPillClass(tbl.floorStatus)]">
                {{ tbl.floorStatus.replace(/_/g, ' ') }}
              </span>
            </div>

            <div class="rounded-[1.5rem] border border-[#f0eadc] bg-[#fffdf8] p-3 shadow-inner">
              <QrCodeBox :value="qrTargetUrl(tbl)" :size="172" :label="`Table-${tbl.tableNumber}`" />
            </div>

            <div class="mt-4 flex w-full items-center justify-between rounded-2xl border border-[#eee5d4] bg-[#fffaf0] px-4 py-3 text-xs">
              <span class="font-semibold text-[#718078]">Demo Table PIN</span>
              <span class="font-mono text-base font-extrabold tracking-[0.2em] text-[#244737]">
                {{ tbl.pinCode || 'Configured' }}
              </span>
            </div>

            <RouterLink
              :to="tableLink(tbl)"
              class="mt-3 inline-flex min-h-12 w-full items-center justify-center gap-2 rounded-xl bg-[#1d513d] px-4 py-3 text-sm font-bold text-white transition hover:bg-[#143d2e] focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[#bb6b30]"
            >
              Open Table {{ tbl.tableNumber }} Menu
              <ExternalLink class="h-4 w-4" />
            </RouterLink>
          </div>
        </div>

        <div v-else class="rounded-[1.75rem] border border-dashed border-[#d9cdb5] bg-white/70 px-5 py-10 text-center sm:px-8">
          <div class="mx-auto flex h-12 w-12 items-center justify-center rounded-2xl bg-[#fff0c2] text-[#a66a1d]">
            <QrCode class="h-5 w-5" />
          </div>
          <h3 class="mt-4 font-extrabold text-[#244737]">Your table QR codes will appear here</h3>
          <p class="mx-auto mt-1 max-w-md text-sm leading-relaxed text-[#718078]">
            Start the backend and make sure PostgreSQL is connected, then refresh this page to load the demo tables.
          </p>
          <button
            type="button"
            @click="loadDemo"
            class="mt-4 inline-flex min-h-11 items-center justify-center gap-2 rounded-xl bg-[#1d513d] px-4 py-2.5 text-sm font-bold text-white transition hover:bg-[#143d2e]"
          >
            <RefreshCw :class="['h-4 w-4', loading ? 'animate-spin' : '']" />
            Refresh demo
          </button>
        </div>
      </section>
    </main>
  </div>
</template>
