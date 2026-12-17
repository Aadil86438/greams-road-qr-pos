<script setup>
import { computed, ref } from 'vue'
import { Plus, Pencil, Check, X } from 'lucide-vue-next'
import { api } from '@/api/client'
import { useNotifications } from '@/composables/useNotifications'
import { formatPaise } from '@/utils/format'

const props = defineProps({
  menu: { type: Object, required: true },
  canEditMenu: { type: Boolean, default: true },
})

const emit = defineEmits(['refresh'])
const notify = useNotifications()

const search = ref('')
const catFilter = ref(0)

// Category Modal
const catModal = ref(false)
const editingCat = ref(null)
const catForm = ref({ name: '', description: '', sortOrder: 1, isActive: true })

// Item Modal
const itemModal = ref(false)
const editingItem = ref(null)
const itemForm = ref({
  categoryId: 0,
  name: '',
  description: '',
  priceRupees: 100,
  prepTimeMinutes: 8,
  isVeg: true,
  isAvailable: true,
  stockQty: '',
  imageUrl: '',
  modifierGroupIds: [],
})

const filteredItems = computed(() => {
  const q = search.value.trim().toLowerCase()
  return (props.menu.items || []).filter((it) => {
    if (catFilter.value && it.categoryId !== catFilter.value) return false
    if (!q) return true
    return it.name.toLowerCase().includes(q) || (it.categoryName || '').toLowerCase().includes(q)
  })
})

function openNewCategory() {
  editingCat.value = null
  catForm.value = { name: '', description: '', sortOrder: (props.menu.categories?.length || 0) + 1, isActive: true }
  catModal.value = true
}

function openEditCategory(cat) {
  editingCat.value = cat
  catForm.value = { name: cat.name, description: cat.description, sortOrder: cat.sortOrder, isActive: cat.isActive }
  catModal.value = true
}

async function saveCategory() {
  try {
    if (editingCat.value) {
      await api.updateCategory(editingCat.value.id, catForm.value)
      notify.success('Category updated')
    } else {
      await api.createCategory(catForm.value)
      notify.success('Category created')
    }
    catModal.value = false
    emit('refresh')
  } catch (err) {
    notify.error(err.message)
  }
}

function openNewItem() {
  editingItem.value = null
  itemForm.value = {
    categoryId: props.menu.categories?.[0]?.id || 0,
    name: '',
    description: '',
    priceRupees: 120,
    prepTimeMinutes: 8,
    isVeg: true,
    isAvailable: true,
    stockQty: '',
    imageUrl: '',
    modifierGroupIds: [],
  }
  itemModal.value = true
}

function openEditItem(it) {
  editingItem.value = it
  itemForm.value = {
    categoryId: it.categoryId,
    name: it.name,
    description: it.description,
    priceRupees: Number((it.pricePaise / 100).toFixed(2)),
    prepTimeMinutes: it.prepTimeMinutes,
    isVeg: it.isVeg,
    isAvailable: it.isAvailable,
    stockQty: it.stockQty !== null && it.stockQty !== undefined ? String(it.stockQty) : '',
    imageUrl: it.imageUrl || '',
    modifierGroupIds: [...(it.modifierGroupIds || [])],
  }
  itemModal.value = true
}

function toggleGroup(gid) {
  const idx = itemForm.value.modifierGroupIds.indexOf(gid)
  if (idx >= 0) itemForm.value.modifierGroupIds.splice(idx, 1)
  else itemForm.value.modifierGroupIds.push(gid)
}

async function saveItem() {
  const pricePaise = Math.round(Number(itemForm.value.priceRupees || 0) * 100)
  const stockRaw = String(itemForm.value.stockQty || '').trim()
  const payload = {
    categoryId: Number(itemForm.value.categoryId),
    name: itemForm.value.name,
    description: itemForm.value.description,
    pricePaise,
    prepTimeMinutes: Number(itemForm.value.prepTimeMinutes || 8),
    isVeg: Boolean(itemForm.value.isVeg),
    isAvailable: Boolean(itemForm.value.isAvailable),
    imageUrl: itemForm.value.imageUrl,
    modifierGroupIds: itemForm.value.modifierGroupIds,
    stockQty: stockRaw !== '' ? Number(stockRaw) : null,
    clearStockLimit: stockRaw === '',
  }
  try {
    if (editingItem.value) {
      await api.updateMenuItem(editingItem.value.id, payload)
      notify.success('Menu item updated')
    } else {
      await api.createMenuItem(payload)
      notify.success('Menu item created')
    }
    itemModal.value = false
    emit('refresh')
  } catch (err) {
    notify.error(err.message)
  }
}

async function toggleAvailability(it) {
  try {
    await api.updateMenuItem(it.id, { isAvailable: !it.isAvailable })
    notify.success(`${it.name} marked ${!it.isAvailable ? 'Available' : 'Out of Stock'}`)
    emit('refresh')
  } catch (err) {
    notify.error(err.message)
  }
}
</script>

<template>
  <div class="space-y-6">
    <!-- Categories Bar -->
    <section v-if="canEditMenu" class="rounded-3xl bg-white border border-zinc-200 p-5 space-y-3">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h2 class="text-base font-bold">Menu Categories</h2>
          <p class="text-xs text-zinc-500">Organize items across customer QR ordering and counter POS</p>
        </div>
        <button
          type="button"
          @click="openNewCategory"
          class="inline-flex items-center gap-1.5 rounded-xl bg-[#18181B] text-white text-xs font-bold px-3.5 py-2 min-h-[40px]"
        >
          <Plus class="w-3.5 h-3.5" />
          New Category
        </button>
      </div>

      <div class="flex flex-wrap gap-2">
        <div
          v-for="cat in menu.categories"
          :key="cat.id"
          :class="[
            'rounded-xl border px-3 py-2 flex items-center gap-2 text-xs',
            cat.isActive ? 'bg-[#FAF8F5] border-zinc-200' : 'bg-zinc-100 border-zinc-200 opacity-60',
          ]"
        >
          <span class="font-bold">{{ cat.name }}</span>
          <span v-if="!cat.isActive" class="text-[10px] font-semibold text-red-600">(Inactive)</span>
          <button type="button" @click="openEditCategory(cat)" aria-label="Edit category" class="p-1 rounded hover:bg-white">
            <Pencil class="w-3.5 h-3.5 text-zinc-600" />
          </button>
        </div>
      </div>
    </section>

    <!-- Items Table -->
    <section class="rounded-3xl bg-white border border-zinc-200 p-5 space-y-4">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div class="flex flex-wrap items-center gap-2 flex-1">
          <input
            v-model="search"
            type="search"
            placeholder="Search menu items..."
            class="rounded-xl border border-zinc-200 bg-[#FAF8F5] px-3 py-2 text-sm min-w-[200px]"
          />
          <select v-model="catFilter" class="rounded-xl border border-zinc-200 bg-[#FAF8F5] px-3 py-2 text-sm">
            <option :value="0">All Categories</option>
            <option v-for="c in menu.categories" :key="c.id" :value="c.id">{{ c.name }}</option>
          </select>
        </div>

        <button
          v-if="canEditMenu"
          type="button"
          @click="openNewItem"
          class="inline-flex items-center gap-1.5 rounded-xl bg-[#10B981] hover:bg-emerald-600 text-white text-xs font-bold px-4 py-2.5 min-h-[42px]"
        >
          <Plus class="w-4 h-4" />
          Add Menu Item
        </button>
      </div>

      <div class="overflow-x-auto">
        <table class="w-full text-left text-sm border-collapse min-w-[540px]">
          <thead>
            <tr class="border-b border-zinc-200 text-xs uppercase text-zinc-500">
              <th class="py-2.5 pr-3">Item</th>
              <th class="py-2.5 px-3">Category</th>
              <th class="py-2.5 px-3">Price</th>
              <th class="py-2.5 px-3">Availability</th>
              <th v-if="canEditMenu" class="py-2.5 pl-3 text-right">Edit</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-zinc-100">
            <tr v-for="it in filteredItems" :key="it.id">
              <td class="py-3 pr-3">
                <div class="font-bold">{{ it.name }}</div>
                <div class="text-xs text-zinc-500 line-clamp-1 max-w-xs">{{ it.description }}</div>
              </td>
              <td class="py-3 px-3 text-xs font-medium text-zinc-600">{{ it.categoryName }}</td>
              <td class="py-3 px-3 font-bold">{{ formatPaise(it.pricePaise) }}</td>
              <td class="py-3 px-3">
                <button
                  type="button"
                  @click="toggleAvailability(it)"
                  :class="[
                    'text-xs font-bold px-2.5 py-1 rounded-full border min-h-[32px]',
                    it.isAvailable
                      ? 'bg-emerald-50 text-emerald-800 border-emerald-200 hover:bg-emerald-100'
                      : 'bg-red-50 text-red-700 border-red-200 hover:bg-red-100',
                  ]"
                >
                  {{ it.isAvailable ? 'Available' : 'Out of Stock' }}
                </button>
              </td>
              <td v-if="canEditMenu" class="py-3 pl-3 text-right">
                <button
                  type="button"
                  @click="openEditItem(it)"
                  class="inline-flex items-center gap-1 rounded-lg border border-zinc-200 px-2.5 py-1.5 text-xs font-semibold hover:bg-zinc-50"
                >
                  <Pencil class="w-3.5 h-3.5" />
                  Edit
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <!-- Category Modal -->
    <div v-if="catModal" class="fixed inset-0 z-50 flex items-center justify-center bg-black/50 p-4">
      <div class="w-full max-w-md bg-white rounded-3xl p-6 space-y-4">
        <div class="flex justify-between items-center">
          <h3 class="text-lg font-bold">{{ editingCat ? 'Edit Category' : 'New Category' }}</h3>
          <button type="button" @click="catModal = false"><X class="w-5 h-5" /></button>
        </div>
        <div class="space-y-3 text-sm">
          <div>
            <label class="block text-xs font-bold text-zinc-500 mb-1">Name</label>
            <input v-model="catForm.name" type="text" class="w-full rounded-xl border border-zinc-200 px-3 py-2" />
          </div>
          <div>
            <label class="block text-xs font-bold text-zinc-500 mb-1">Description</label>
            <input v-model="catForm.description" type="text" class="w-full rounded-xl border border-zinc-200 px-3 py-2" />
          </div>
          <div class="grid grid-cols-2 gap-3">
            <div>
              <label class="block text-xs font-bold text-zinc-500 mb-1">Sort Order</label>
              <input v-model.number="catForm.sortOrder" type="number" class="w-full rounded-xl border border-zinc-200 px-3 py-2" />
            </div>
            <label class="flex items-center gap-2 pt-5 font-semibold">
              <input v-model="catForm.isActive" type="checkbox" />
              Active
            </label>
          </div>
        </div>
        <div class="flex gap-2.5">
          <button type="button" @click="catModal = false" class="flex-1 rounded-xl border border-zinc-200 py-2.5 text-sm font-semibold">Cancel</button>
          <button type="button" @click="saveCategory" class="flex-1 rounded-xl bg-[#18181B] text-white py-2.5 text-sm font-bold">Save</button>
        </div>
      </div>
    </div>

    <!-- Item Modal -->
    <div v-if="itemModal" class="fixed inset-0 z-50 flex items-center justify-center bg-black/50 p-4">
      <div class="w-full max-w-lg bg-white rounded-3xl p-6 space-y-4 max-h-[90vh] overflow-y-auto">
        <div class="flex justify-between items-center">
          <h3 class="text-lg font-bold">{{ editingItem ? 'Edit Menu Item' : 'Add Menu Item' }}</h3>
          <button type="button" @click="itemModal = false"><X class="w-5 h-5" /></button>
        </div>

        <div class="space-y-3 text-sm">
          <div>
            <label class="block text-xs font-bold text-zinc-500 mb-1">Category</label>
            <select v-model="itemForm.categoryId" class="w-full rounded-xl border border-zinc-200 px-3 py-2">
              <option v-for="c in menu.categories" :key="c.id" :value="c.id">{{ c.name }}</option>
            </select>
          </div>
          <div>
            <label class="block text-xs font-bold text-zinc-500 mb-1">Item Name</label>
            <input v-model="itemForm.name" type="text" class="w-full rounded-xl border border-zinc-200 px-3 py-2" />
          </div>
          <div>
            <label class="block text-xs font-bold text-zinc-500 mb-1">Description</label>
            <textarea v-model="itemForm.description" rows="2" class="w-full rounded-xl border border-zinc-200 px-3 py-2" />
          </div>
          <div class="grid grid-cols-3 gap-2.5">
            <div>
              <label class="block text-xs font-bold text-zinc-500 mb-1">Price (₹)</label>
              <input v-model.number="itemForm.priceRupees" type="number" min="0" step="1" class="w-full rounded-xl border border-zinc-200 px-3 py-2" />
            </div>
            <div>
              <label class="block text-xs font-bold text-zinc-500 mb-1">Prep (min)</label>
              <input v-model.number="itemForm.prepTimeMinutes" type="number" min="1" class="w-full rounded-xl border border-zinc-200 px-3 py-2" />
            </div>
            <div>
              <label class="block text-xs font-bold text-zinc-500 mb-1">Stock Qty</label>
              <input v-model="itemForm.stockQty" type="number" min="0" placeholder="Unlimited" class="w-full rounded-xl border border-zinc-200 px-3 py-2" />
            </div>
          </div>
          <div>
            <label class="block text-xs font-bold text-zinc-500 mb-1">Image URL (Optional)</label>
            <input v-model="itemForm.imageUrl" type="url" placeholder="https://..." class="w-full rounded-xl border border-zinc-200 px-3 py-2" />
          </div>
          <div class="flex gap-5 pt-1">
            <label class="flex items-center gap-2 font-semibold">
              <input v-model="itemForm.isVeg" type="checkbox" /> Vegetarian
            </label>
            <label class="flex items-center gap-2 font-semibold">
              <input v-model="itemForm.isAvailable" type="checkbox" /> Available
            </label>
          </div>
          <div v-if="menu.modifierGroups?.length">
            <div class="text-xs font-bold text-zinc-500 mb-1.5">Applicable Modifier Groups</div>
            <div class="flex flex-wrap gap-2">
              <button
                v-for="mg in menu.modifierGroups"
                :key="mg.id"
                type="button"
                @click="toggleGroup(mg.id)"
                :class="[
                  'inline-flex items-center gap-1.5 px-3 py-1.5 rounded-xl border text-xs font-semibold',
                  itemForm.modifierGroupIds.includes(mg.id) ? 'bg-zinc-900 text-white border-zinc-900' : 'bg-[#FAF8F5] border-zinc-200',
                ]"
              >
                <Check v-if="itemForm.modifierGroupIds.includes(mg.id)" class="w-3.5 h-3.5" />
                {{ mg.name }}
              </button>
            </div>
          </div>
        </div>

        <div class="flex gap-2.5 pt-2">
          <button type="button" @click="itemModal = false" class="flex-1 rounded-xl border border-zinc-200 py-3 text-sm font-semibold">Cancel</button>
          <button type="button" @click="saveItem" class="flex-1 rounded-xl bg-[#18181B] text-white py-3 text-sm font-bold">Save Item</button>
        </div>
      </div>
    </div>
  </div>
</template>
