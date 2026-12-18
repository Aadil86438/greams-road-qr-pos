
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
  MapPin,
  ShoppingBag,
  Heart,
  Zap,
  Clock,
  Smile,
  Leaf,
  IceCream,
  Citrus,
  ArrowRight,
  Star,
} from 'lucide-vue-next'

import { api } from '@/api/client'
import QrCodeBox from '@/components/common/QrCodeBox.vue'

const loading = ref(true)
const backendUp = ref(false)
const dbReady = ref(false)
const connectionWarning = ref('')
const demoConfig = ref(null)

const tableAccentClasses = [
  'from-purple-500 to-pink-400',
  'from-orange-400 to-yellow-300',
  'from-green-400 to-emerald-300',
]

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
    connectionWarning.value =
      err.message || 'Cannot connect to backend at localhost:8080'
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

const floorPillClass = (status) => {
  return status === 'AVAILABLE'
    ? 'bg-emerald-100 text-emerald-700 border-emerald-200'
    : 'bg-orange-100 text-orange-800 border-orange-200'
}

onMounted(loadDemo)
</script>

<template>
  <div class="min-h-screen overflow-hidden bg-[#FDF8FF] text-[#251044]">

    <!-- NAVBAR -->
    <header class="sticky top-0 z-50 border-b border-purple-100/80 bg-white/85 backdrop-blur-2xl">
      <div class="mx-auto flex max-w-7xl items-center justify-between gap-4 px-4 py-4 sm:px-6 lg:px-8">

        <!-- BRAND -->
        <RouterLink to="/" class="flex shrink-0 items-center gap-3">
          <div class="flex h-12 w-12 items-center justify-center rounded-2xl bg-gradient-to-br from-purple-600 to-purple-800 text-white shadow-lg shadow-purple-300/50">
            <Citrus class="h-7 w-7" />
          </div>

          <div>
            <h1 class="text-lg font-black tracking-tight text-[#251044] sm:text-xl">
              Fruit Bliss<span class="text-orange-500">.</span>
            </h1>
            <p class="text-[10px] font-semibold tracking-widest text-purple-400">
              JUICES · DESSERTS · MORE
            </p>
          </div>
        </RouterLink>

        <!-- NAV LINKS -->
        <nav class="hidden items-center gap-7 text-sm font-bold text-purple-900/70 lg:flex">
          <RouterLink to="/" class="text-purple-700 transition hover:text-orange-500">
            Home
          </RouterLink>

          <RouterLink to="/kitchen" class="transition hover:text-orange-500">
            Kitchen
          </RouterLink>

          <RouterLink to="/counter" class="transition hover:text-orange-500">
            Counter
          </RouterLink>

          <a href="#tables" class="transition hover:text-orange-500">
            Order Now
          </a>
        </nav>

        <!-- STATUS + REFRESH -->
        <div class="flex items-center gap-2">
          <div
            :class="[
              'hidden items-center gap-2 rounded-full px-3 py-2 text-[11px] font-bold sm:flex',
              backendUp && dbReady
                ? 'bg-emerald-50 text-emerald-700'
                : 'bg-orange-50 text-orange-700'
            ]"
          >
            <CheckCircle2 v-if="backendUp && dbReady" class="h-4 w-4" />
            <AlertTriangle v-else class="h-4 w-4" />

            {{ backendUp && dbReady ? 'System Online' : backendUp ? 'Database Offline' : 'Backend Offline' }}
          </div>

          <button
            type="button"
            @click="loadDemo"
            aria-label="Refresh"
            class="flex h-10 items-center gap-2 rounded-full bg-purple-700 px-4 text-xs font-bold text-white shadow-md shadow-purple-200 transition hover:-translate-y-0.5 hover:bg-purple-800"
          >
            <RefreshCw :class="['h-4 w-4', loading ? 'animate-spin' : '']" />
            <span class="hidden sm:inline">Refresh</span>
          </button>
        </div>
      </div>
    </header>

    <main class="mx-auto max-w-7xl space-y-12 px-4 py-6 sm:px-6 sm:py-10 lg:px-8">

      <!-- CONNECTION WARNING -->
      <div
        v-if="connectionWarning"
        class="flex items-start gap-3 rounded-2xl border border-orange-200 bg-orange-50 p-5 text-orange-950"
      >
        <ShieldAlert class="mt-0.5 h-5 w-5 shrink-0" />

        <div class="text-sm">
          <h3 class="font-extrabold">Backend Connection Required</h3>
          <p class="mt-1 leading-relaxed">
            {{ connectionWarning }}. Ensure PostgreSQL is running and start the Go backend using
            <code class="rounded bg-orange-100 px-1.5 py-0.5 font-mono">
              cd backend && go run .
            </code>
          </p>
        </div>
      </div>

      <!-- HERO SECTION -->
      <section class="relative isolate grid items-center gap-8 overflow-hidden rounded-[2.5rem] bg-gradient-to-br from-[#F3E3FF] via-[#F9E8FF] to-[#FFE9DF] p-6 sm:p-10 lg:grid-cols-2 lg:p-14">

        <!-- Decorative circles -->
        <div class="pointer-events-none absolute -right-20 -top-24 -z-10 h-80 w-80 rounded-full bg-pink-300/30 blur-3xl"></div>
        <div class="pointer-events-none absolute -bottom-28 left-1/3 -z-10 h-72 w-72 rounded-full bg-orange-300/30 blur-3xl"></div>

        <!-- HERO TEXT -->
        <div class="relative z-10">

          <div class="inline-flex items-center gap-2 rounded-full border border-purple-200 bg-white/70 px-4 py-2 text-xs font-extrabold uppercase tracking-widest text-purple-700 shadow-sm">
            <Sparkles class="h-4 w-4 text-orange-500" />
            Freshness in every sip
          </div>

          <p class="mt-8 font-serif text-xl italic text-purple-700 sm:text-2xl">
            Sip the freshness.
          </p>

          <h2 class="mt-3 text-5xl font-black leading-[1.08] tracking-tight text-[#251044] sm:text-6xl lg:text-7xl">
            Good Fruit.
            <span class="block bg-gradient-to-r from-purple-700 via-purple-600 to-orange-500 bg-clip-text text-transparent">
              Great Moments.
            </span>
          </h2>

          <p class="mt-6 max-w-lg text-base leading-7 text-purple-900/65 sm:text-lg">
            Fresh juices, creamy shakes, delicious desserts and little
            moments of happiness. Your favourite flavours are just a scan away.
          </p>

          <!-- FEATURES -->
          <div class="mt-7 flex flex-wrap gap-2">
            <span class="inline-flex items-center gap-2 rounded-full bg-white/80 px-4 py-2 text-xs font-bold text-purple-800 shadow-sm">
              <Zap class="h-4 w-4 text-orange-500" />
              Quick Ordering
            </span>

            <span class="inline-flex items-center gap-2 rounded-full bg-white/80 px-4 py-2 text-xs font-bold text-purple-800 shadow-sm">
              <Leaf class="h-4 w-4 text-green-500" />
              Fresh Ingredients
            </span>

            <span class="inline-flex items-center gap-2 rounded-full bg-white/80 px-4 py-2 text-xs font-bold text-purple-800 shadow-sm">
              <Heart class="h-4 w-4 text-pink-500" />
              Made With Love
            </span>
          </div>

          <div class="mt-9 flex flex-wrap items-center gap-4">
            <a
              href="#tables"
              class="inline-flex items-center gap-3 rounded-2xl bg-purple-700 px-7 py-4 text-sm font-extrabold text-white shadow-xl shadow-purple-300/60 transition hover:-translate-y-1 hover:bg-purple-800"
            >
              Explore Menu
              <ArrowRight class="h-5 w-5" />
            </a>

            <div class="flex items-center gap-2 text-xs font-bold text-purple-800/60">
              <Star class="h-4 w-4 fill-yellow-400 text-yellow-400" />
              Freshly made for you
            </div>
          </div>
        </div>

        <!-- HERO IMAGE -->
        <div class="relative flex min-h-[330px] items-center justify-center sm:min-h-[450px]">

          <div class="absolute h-64 w-64 rounded-full bg-gradient-to-br from-orange-300 to-pink-300 opacity-60 blur-3xl sm:h-96 sm:w-96"></div>

          <div class="relative z-10 w-full max-w-xl">

            <img
              src="https://images.unsplash.com/photo-1622597467836-f3285f2131b8?w=1000&auto=format&fit=crop&q=85"
              alt="Fresh tropical fruit juice"
              class="h-[320px] w-full rounded-[2.5rem] object-cover shadow-2xl shadow-purple-900/20 sm:h-[430px]"
            />

            <!-- Floating card -->
            <div class="absolute -bottom-5 -left-3 rounded-2xl border border-white/70 bg-white/90 p-4 shadow-xl backdrop-blur-xl sm:-left-7">
              <div class="flex items-center gap-3">
                <div class="flex h-11 w-11 items-center justify-center rounded-xl bg-orange-100 text-orange-600">
                  <IceCream class="h-6 w-6" />
                </div>

                <div>
                  <p class="text-xs font-extrabold text-purple-950">Sweet happiness</p>
                  <p class="mt-1 text-[10px] text-purple-500">Every single day!</p>
                </div>
              </div>
            </div>

            <!-- Floating badge -->
            <div class="absolute -right-2 top-5 flex h-20 w-20 rotate-12 flex-col items-center justify-center rounded-full bg-yellow-300 text-center shadow-xl sm:-right-5 sm:h-24 sm:w-24">
              <Sparkles class="h-5 w-5 text-purple-800" />
              <span class="mt-1 text-[10px] font-black uppercase leading-tight text-purple-950">
                100%<br />Yummy
              </span>
            </div>

          </div>
        </div>
      </section>

      <!-- CATEGORY STRIP -->
      <section class="grid grid-cols-2 gap-3 sm:grid-cols-4">

        <div class="flex items-center gap-3 rounded-2xl bg-orange-50 p-4">
          <div class="flex h-11 w-11 items-center justify-center rounded-xl bg-orange-100 text-orange-600">
            <Citrus class="h-6 w-6" />
          </div>
          <div>
            <h3 class="text-sm font-extrabold text-purple-950">Fresh Juices</h3>
            <p class="text-[10px] text-purple-500">Pure freshness</p>
          </div>
        </div>

        <div class="flex items-center gap-3 rounded-2xl bg-pink-50 p-4">
          <div class="flex h-11 w-11 items-center justify-center rounded-xl bg-pink-100 text-pink-600">
            <Heart class="h-6 w-6" />
          </div>
          <div>
            <h3 class="text-sm font-extrabold text-purple-950">Milkshakes</h3>
            <p class="text-[10px] text-purple-500">Creamy goodness</p>
          </div>
        </div>

        <div class="flex items-center gap-3 rounded-2xl bg-purple-50 p-4">
          <div class="flex h-11 w-11 items-center justify-center rounded-xl bg-purple-100 text-purple-600">
            <IceCream class="h-6 w-6" />
          </div>
          <div>
            <h3 class="text-sm font-extrabold text-purple-950">Desserts</h3>
            <p class="text-[10px] text-purple-500">Sweet moments</p>
          </div>
        </div>

        <div class="flex items-center gap-3 rounded-2xl bg-green-50 p-4">
          <div class="flex h-11 w-11 items-center justify-center rounded-xl bg-green-100 text-green-600">
            <Leaf class="h-6 w-6" />
          </div>
          <div>
            <h3 class="text-sm font-extrabold text-purple-950">Fresh Fruits</h3>
            <p class="text-[10px] text-purple-500">Nature's goodness</p>
          </div>
        </div>

      </section>

      <!-- ADMIN DASHBOARD CARDS -->
      <section>
        <div class="mb-6">
          <p class="text-xs font-extrabold uppercase tracking-[0.2em] text-orange-500">
            Manage your experience
          </p>
          <h2 class="mt-2 text-3xl font-black tracking-tight text-[#251044]">
            Your Store, Your Control.
          </h2>
          <p class="mt-2 text-sm text-purple-900/55">
            Everything you need to manage daily restaurant operations.
          </p>
        </div>

        <div class="grid gap-5 md:grid-cols-2">

          <!-- KITCHEN -->
          <RouterLink
            to="/kitchen"
            class="group relative isolate flex min-h-[230px] flex-col justify-between overflow-hidden rounded-[2rem] bg-gradient-to-br from-[#FFE5DC] to-[#FFC9B7] p-7 transition duration-300 hover:-translate-y-2 hover:shadow-xl hover:shadow-orange-200"
          >
            <div class="absolute -right-12 -top-12 -z-10 h-48 w-48 rounded-full bg-white/40 blur-2xl"></div>

            <div class="flex items-start justify-between">
              <div class="flex h-14 w-14 items-center justify-center rounded-2xl bg-white text-orange-600 shadow-sm">
                <ChefHat class="h-7 w-7" />
              </div>

              <div class="flex h-10 w-10 items-center justify-center rounded-full bg-white/70 text-orange-700 transition group-hover:translate-x-1 group-hover:-translate-y-1">
                <ArrowUpRight class="h-5 w-5" />
              </div>
            </div>

            <div>
              <span class="text-xs font-bold uppercase tracking-widest text-orange-700">
                Live operations
              </span>
              <h3 class="mt-2 text-2xl font-black text-[#542A29]">
                Kitchen Display
              </h3>
              <p class="mt-2 max-w-sm text-sm leading-relaxed text-[#79504A]">
                Manage incoming orders, preparation timers, modifiers and kitchen updates.
              </p>
            </div>
          </RouterLink>

          <!-- COUNTER -->
          <RouterLink
            to="/counter"
            class="group relative isolate flex min-h-[230px] flex-col justify-between overflow-hidden rounded-[2rem] bg-gradient-to-br from-[#E5F7DF] to-[#C7EAC5] p-7 transition duration-300 hover:-translate-y-2 hover:shadow-xl hover:shadow-green-200"
          >
            <div class="absolute -right-12 -top-12 -z-10 h-48 w-48 rounded-full bg-white/50 blur-2xl"></div>

            <div class="flex items-start justify-between">
              <div class="flex h-14 w-14 items-center justify-center rounded-2xl bg-white text-green-700 shadow-sm">
                <Store class="h-7 w-7" />
              </div>

              <div class="flex h-10 w-10 items-center justify-center rounded-full bg-white/70 text-green-800 transition group-hover:translate-x-1 group-hover:-translate-y-1">
                <ArrowUpRight class="h-5 w-5" />
              </div>
            </div>

            <div>
              <span class="text-xs font-bold uppercase tracking-widest text-green-700">
                Store management
              </span>
              <h3 class="mt-2 text-2xl font-black text-[#23492B]">
                Counter & Store
              </h3>
              <p class="mt-2 max-w-sm text-sm leading-relaxed text-[#527257]">
                Manage tables, walk-in orders, cash collection, menu prices and daily sales.
              </p>
            </div>
          </RouterLink>

        </div>
      </section>

      <!-- DEMO INFORMATION -->
      <section class="relative isolate overflow-hidden rounded-[2rem] bg-gradient-to-r from-[#35106E] via-[#5714A7] to-[#7925B8] p-6 text-white shadow-xl shadow-purple-200 sm:p-9">

        <div class="absolute -right-20 -top-28 -z-10 h-80 w-80 rounded-full bg-pink-400/20 blur-3xl"></div>
        <div class="absolute -bottom-28 left-1/3 -z-10 h-72 w-72 rounded-full bg-orange-400/20 blur-3xl"></div>

        <div class="grid items-center gap-7 md:grid-cols-2">

          <div>
            <div class="inline-flex items-center gap-2 rounded-full border border-white/20 bg-white/10 px-3 py-1.5 text-xs font-bold text-purple-100">
              <Sparkles class="h-4 w-4 text-yellow-300" />
              DEMO ENVIRONMENT
            </div>

            <h2 class="mt-5 text-3xl font-black sm:text-4xl">
              A little sweetness.
              <span class="block text-yellow-300">A lot of happiness.</span>
            </h2>

            <p class="mt-3 max-w-md text-sm leading-relaxed text-purple-100/80">
              Explore the complete digital ordering experience.
              Scan a table, browse the menu and experience seamless ordering.
            </p>
          </div>

          <div class="grid grid-cols-2 gap-3">

            <div class="rounded-2xl border border-white/15 bg-white/10 p-5 backdrop-blur-xl">
              <div class="flex h-10 w-10 items-center justify-center rounded-xl bg-yellow-300 text-purple-900">
                <ShoppingBag class="h-5 w-5" />
              </div>

              <p class="mt-4 text-xs font-semibold text-purple-100/70">
                Demo Payment PIN
              </p>

              <p class="mt-1 text-2xl font-black tracking-[0.2em] text-yellow-300">
                {{ demoConfig?.demoPaymentPin || '1101' }}
              </p>

              <p class="mt-1 text-[10px] text-purple-100/60">
                Simulated gateway only
              </p>
            </div>

            <div class="rounded-2xl border border-white/15 bg-white/10 p-5 backdrop-blur-xl">
              <div class="flex h-10 w-10 items-center justify-center rounded-xl bg-pink-300 text-purple-900">
                <MapPin class="h-5 w-5" />
              </div>

              <p class="mt-4 text-xs font-semibold text-purple-100/70">
                Active Outlet
              </p>

              <p class="mt-1 text-lg font-black leading-tight text-white">
                {{ demoConfig?.branch?.name || 'Greams Road Flagship' }}
              </p>

              <p class="mt-2 text-[10px] text-purple-100/60">
                GST 5% · INR (₹)
              </p>
            </div>

          </div>
        </div>
      </section>

      <!-- TABLE SELECTION -->
      <section id="tables" class="scroll-mt-28 pb-8">

        <div class="mb-7 flex flex-col justify-between gap-4 sm:flex-row sm:items-end">

          <div>
            <div class="inline-flex items-center gap-2 rounded-full bg-purple-100 px-3 py-1.5 text-xs font-extrabold text-purple-700">
              <QrCode class="h-4 w-4" />
              QR ORDERING EXPERIENCE
            </div>

            <h2 class="mt-4 text-3xl font-black tracking-tight text-[#251044] sm:text-4xl">
              Scan. Sip. Enjoy.
            </h2>

            <p class="mt-2 max-w-xl text-sm leading-relaxed text-purple-900/55">
              Select your table, scan its QR code and explore our delicious menu.
              Your next favourite drink is waiting!
            </p>
          </div>

          <div class="flex w-fit items-center gap-2 rounded-2xl bg-yellow-100 px-4 py-3 text-xs font-bold text-yellow-900">
            <Smile class="h-5 w-5 text-orange-500" />
            Made for good days
          </div>

        </div>

        <!-- LOADING -->
        <div
          v-if="loading"
          class="grid gap-5 sm:grid-cols-2 lg:grid-cols-3"
        >
          <div
            v-for="n in 3"
            :key="n"
            class="h-[390px] animate-pulse rounded-[2rem] bg-white shadow-sm"
          ></div>
        </div>

        <!-- TABLE CARDS -->
        <div
          v-else-if="demoConfig?.tables?.length"
          class="grid gap-5 sm:grid-cols-2 lg:grid-cols-3"
        >

          <div
            v-for="(tbl, index) in demoConfig.tables"
            :key="tbl.id"
            class="group relative flex flex-col overflow-hidden rounded-[2rem] border border-purple-100 bg-white p-5 shadow-sm transition duration-300 hover:-translate-y-2 hover:border-purple-300 hover:shadow-xl hover:shadow-purple-100 sm:p-6"
          >

            <!-- Top accent -->
            <div
              :class="[
                'absolute inset-x-0 top-0 h-2 bg-gradient-to-r',
                tableAccentClasses[index % tableAccentClasses.length]
              ]"
            ></div>

            <!-- Table header -->
            <div class="mt-2 flex items-start justify-between gap-3">

              <div>
                <p class="text-[10px] font-extrabold uppercase tracking-widest text-purple-400">
                  Table {{ tbl.tableNumber }}
                </p>

                <h3 class="mt-1 text-xl font-black text-[#251044]">
                  {{ tbl.label }}
                </h3>

                <p class="mt-1 text-xs text-purple-400">
                  Seats {{ tbl.capacity }}
                </p>
              </div>

              <span
                :class="[
                  'rounded-full border px-3 py-1.5 text-[10px] font-extrabold uppercase',
                  floorPillClass(tbl.floorStatus)
                ]"
              >
                {{ tbl.floorStatus.replace(/_/g, ' ') }}
              </span>
            </div>

            <!-- QR CODE -->
            <div class="mt-6 flex flex-col items-center rounded-2xl border border-purple-100 bg-gradient-to-br from-[#F8F0FF] to-[#FFF6EF] p-5">

              <div class="mb-3 flex items-center gap-2 text-xs font-bold text-purple-700">
                <QrCode class="h-4 w-4" />
                Scan to explore menu
              </div>

              <div class="rounded-2xl border-4 border-white bg-white p-2 shadow-md">
                <QrCodeBox
                  :value="qrTargetUrl(tbl)"
                  :size="172"
                  :label="`Table-${tbl.tableNumber}`"
                />
              </div>

              <p class="mt-3 text-[10px] font-medium text-purple-400">
                Unique QR code · Secure table token
              </p>
            </div>

            <!-- PIN -->
            <div class="mt-4 flex items-center justify-between rounded-xl bg-purple-50 px-4 py-3">
              <div>
                <p class="text-[10px] font-bold uppercase tracking-wider text-purple-400">
                  Demo Table PIN
                </p>

                <p class="mt-1 font-mono text-lg font-black tracking-[0.2em] text-purple-800">
                  {{ tbl.pinCode || 'Configured' }}
                </p>
              </div>

              <div class="flex h-10 w-10 items-center justify-center rounded-xl bg-white text-purple-600">
                <ShieldAlert class="h-5 w-5" />
              </div>
            </div>

            <!-- OPEN MENU -->
            <RouterLink
              :to="tableLink(tbl)"
              class="mt-4 inline-flex min-h-12 w-full items-center justify-center gap-2 rounded-xl bg-gradient-to-r from-purple-700 to-purple-600 px-4 py-3 text-sm font-extrabold text-white shadow-lg shadow-purple-200 transition hover:-translate-y-0.5 hover:from-orange-500 hover:to-orange-400 hover:shadow-orange-200 focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-purple-600"
            >
              Open Table {{ tbl.tableNumber }} Menu
              <ArrowUpRight class="h-4 w-4" />
            </RouterLink>

          </div>
        </div>

        <!-- EMPTY STATE -->
        <div
          v-else
          class="rounded-[2rem] border-2 border-dashed border-purple-200 bg-white px-5 py-14 text-center"
        >
          <div class="mx-auto flex h-16 w-16 items-center justify-center rounded-2xl bg-purple-100 text-purple-600">
            <QrCode class="h-8 w-8" />
          </div>

          <h3 class="mt-5 text-xl font-black text-purple-950">
            Your tables are waiting!
          </h3>

          <p class="mx-auto mt-2 max-w-md text-sm leading-relaxed text-purple-500">
            Start your backend and make sure PostgreSQL is connected.
            Refresh this page to load the demo tables.
          </p>

          <button
            type="button"
            @click="loadDemo"
            class="mt-6 inline-flex items-center gap-2 rounded-xl bg-purple-700 px-6 py-3 text-sm font-bold text-white transition hover:bg-purple-800"
          >
            <RefreshCw :class="['h-4 w-4', loading ? 'animate-spin' : '']" />
            Refresh Tables
          </button>
        </div>
      </section>

      <!-- FOOTER -->
      <footer class="border-t border-purple-100 py-8">

        <div class="flex flex-col items-center justify-between gap-5 sm:flex-row">

          <div class="flex items-center gap-3">
            <div class="flex h-10 w-10 items-center justify-center rounded-xl bg-purple-700 text-white">
              <Citrus class="h-5 w-5" />
            </div>

            <div>
              <h3 class="text-sm font-black text-purple-950">
                Fruit Bliss.
              </h3>
              <p class="text-[10px] text-purple-400">
                Freshness in every sip.
              </p>
            </div>
          </div>

          <div class="text-center text-xs text-purple-400 sm:text-right">
            <p>Made with love and a little sunshine.</p>
            <p class="mt-1">Greams Road · Chennai</p>
          </div>

        </div>
      </footer>

    </main>
  </div>
</template>
