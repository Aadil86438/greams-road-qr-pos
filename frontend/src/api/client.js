const API_BASE = (import.meta.env.VITE_API_BASE_URL || '').replace(/\/$/, '')

let staffCsrfToken = ''

export function currentStaffScope() {
  if (typeof window === 'undefined') return ''
  const p = window.location.pathname || ''
  if (p.startsWith('/kitchen')) return 'kitchen'
  if (p.startsWith('/counter')) return 'counter'
  if (p.startsWith('/admin')) return 'admin'
  return ''
}

export function setStaffCsrfToken(token) {
  staffCsrfToken = token || ''
}

export function getStaffCsrfToken() {
  if (staffCsrfToken) return staffCsrfToken
  const scope = currentStaffScope()
  const cookieName = scope ? `fs_csrf_${scope}` : 'fs_csrf_token'
  const escaped = cookieName.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
  const match = document.cookie.match(new RegExp(`(?:^|;\\s*)${escaped}=([^;]+)`))
  if (match) return decodeURIComponent(match[1])
  const fallback = document.cookie.match(/(?:^|;\s*)fs_csrf_token=([^;]+)/)
  return fallback ? decodeURIComponent(fallback[1]) : ''
}

export class ApiError extends Error {
  constructor(message, { status = 500, code = 'ERR_SYS_001', details = [] } = {}) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.details = details
  }
}

async function request(method, path, { body, idempotencyKey, includeCsrf = false, signal } = {}) {
  const headers = {
    Accept: 'application/json',
  }
  if (body !== undefined) {
    headers['Content-Type'] = 'application/json'
  }
  if (idempotencyKey) {
    headers['Idempotency-Key'] = idempotencyKey
  }
  const scope = currentStaffScope()
  if (scope && (path.startsWith('/api/staff') || path.startsWith('/api/kitchen') || path.startsWith('/api/counter') || path.startsWith('/api/admin'))) {
    headers['X-Staff-Scope'] = scope
  }
  if (includeCsrf && ['POST', 'PUT', 'PATCH', 'DELETE'].includes(method)) {
    const csrf = getStaffCsrfToken()
    if (csrf) {
      headers['X-CSRF-Token'] = csrf
    }
  }

  let res
  try {
    res = await fetch(`${API_BASE}${path}`, {
      method,
      headers,
      credentials: 'include',
      body: body !== undefined ? JSON.stringify(body) : undefined,
      signal,
    })
  } catch (err) {
    if (err?.name === 'AbortError') throw err
    throw new ApiError('Unable to reach server. Please check your connection.', {
      status: 0,
      code: 'ERR_NETWORK',
    })
  }

  let payload = null
  try {
    payload = await res.json()
  } catch {
    payload = null
  }

  if (!res.ok) {
    const errInfo = payload?.error || {}
    throw new ApiError(errInfo.message || `Request failed (${res.status})`, {
      status: res.status,
      code: errInfo.errorCode || 'ERR_HTTP',
      details: errInfo.details || [],
    })
  }

  return payload?.data
}

export const api = {
  // Health & Demo
  getHealth: () => request('GET', '/api/health'),
  getReady: () => request('GET', '/api/ready'),
  getDemoConfig: () => request('GET', '/api/demo/config'),

  // Customer
  resolveTableQR: (token) => request('GET', `/api/customer/tables/${encodeURIComponent(token)}`),
  startTableSession: (qrToken, pin) =>
    request('POST', '/api/customer/sessions/start', { body: { qrToken, pin } }),
  recoverTableSession: (qrToken, pin) =>
    request('POST', '/api/customer/sessions/recover', { body: { qrToken, pin } }),
  getCustomerSession: () => request('GET', '/api/customer/session'),
  getCustomerMenu: () => request('GET', '/api/customer/menu'),
  mutateCartItem: (payload) => request('POST', '/api/customer/cart/items', { body: payload }),
  discardCart: () => request('POST', '/api/customer/cart/discard', { body: {} }),
  submitCustomerOrder: (idempotencyKey) =>
    request('POST', '/api/customer/orders', { body: {}, idempotencyKey }),
  generateBill: (idempotencyKey) =>
    request('POST', '/api/customer/bills/generate', { body: {}, idempotencyKey }),
  reopenMenu: () => request('POST', '/api/customer/bills/reopen', { body: {} }),
  payOnlineDemo: (method, pin, idempotencyKey) =>
    request('POST', '/api/customer/payments/online', { body: { method, pin }, idempotencyKey }),
  selectCashPayment: () => request('POST', '/api/customer/payments/cash', { body: {} }),
  switchToOnlinePayment: () => request('POST', '/api/customer/payments/switch-online', { body: {} }),

  // Staff Auth
  demoStaffLogin: async (username) => {
    const scope = currentStaffScope()
    const data = await request('POST', '/api/staff/demo-login', { body: { username, scope } })
    if (data?.csrfToken) setStaffCsrfToken(data.csrfToken)
    return data
  },
  staffLogout: async () => {
    const data = await request('POST', '/api/staff/logout', { body: {}, includeCsrf: true })
    setStaffCsrfToken('')
    return data
  },
  getStaffMe: async () => {
    const data = await request('GET', '/api/staff/me')
    if (data?.csrfToken) setStaffCsrfToken(data.csrfToken)
    return data
  },

  // Kitchen
  getKitchenTickets: (includeServed = false) =>
    request('GET', `/api/kitchen/tickets?includeServed=${includeServed ? 'true' : 'false'}`),
  updateKitchenOrderStatus: (orderId, status) =>
    request('POST', `/api/kitchen/orders/${orderId}/status`, { body: { status }, includeCsrf: true }),

  // Cashier & Floor
  getCounterFloor: () => request('GET', '/api/counter/floor'),
  getTableDetail: (tableId) => request('GET', `/api/counter/tables/${tableId}`),
  getCounterMenu: () => request('GET', '/api/counter/menu'),
  submitManualOrder: (payload, idempotencyKey) =>
    request('POST', '/api/counter/orders', { body: payload, idempotencyKey, includeCsrf: true }),
  serveOrder: (orderId) =>
    request('POST', `/api/counter/orders/${orderId}/serve`, { body: {}, includeCsrf: true }),
  cancelOrderItem: (itemId, payload) =>
    request('POST', `/api/counter/order-items/${itemId}/cancel`, { body: payload, includeCsrf: true }),
  generateStaffBill: (tableId, requestCash = false) =>
    request('POST', `/api/counter/tables/${tableId}/bill`, { body: { requestCash }, includeCsrf: true }),
  confirmCashReceived: (billId, idempotencyKey) =>
    request('POST', `/api/counter/bills/${billId}/confirm-cash`, { body: {}, idempotencyKey, includeCsrf: true }),
  closePaidSession: (tableId) =>
    request('POST', `/api/counter/tables/${tableId}/close-paid`, { body: {}, includeCsrf: true }),
  markTableReady: (tableId) =>
    request('POST', `/api/counter/tables/${tableId}/mark-ready`, { body: {}, includeCsrf: true }),
  forceCloseTable: (tableId, reason) =>
    request('POST', `/api/counter/tables/${tableId}/force-close`, { body: { reason }, includeCsrf: true }),
  getCounterRevenue: (dateStr = '') =>
    request('GET', `/api/counter/revenue${dateStr ? `?date=${encodeURIComponent(dateStr)}` : ''}`),

  // Admin
  getAdminOverview: (dateStr = '') =>
    request('GET', `/api/admin/overview${dateStr ? `?date=${encodeURIComponent(dateStr)}` : ''}`),
  getAdminMenu: () => request('GET', '/api/admin/menu'),
  createCategory: (payload) => request('POST', '/api/admin/categories', { body: payload, includeCsrf: true }),
  updateCategory: (id, payload) => request('PATCH', `/api/admin/categories/${id}`, { body: payload, includeCsrf: true }),
  createMenuItem: (payload) => request('POST', '/api/admin/items', { body: payload, includeCsrf: true }),
  updateMenuItem: (id, payload) => request('PATCH', `/api/admin/items/${id}`, { body: payload, includeCsrf: true }),
  getAdminTables: () => request('GET', '/api/admin/tables'),
  createTable: (payload) => request('POST', '/api/admin/tables', { body: payload, includeCsrf: true }),
  updateTable: (id, payload) => request('PATCH', `/api/admin/tables/${id}`, { body: payload, includeCsrf: true }),
  rotateTableQR: (id) => request('POST', `/api/admin/tables/${id}/rotate-qr`, { body: {}, includeCsrf: true }),
  updateBranchSettings: (payload) => request('PATCH', '/api/admin/settings', { body: payload, includeCsrf: true }),
  listStaffUsers: () => request('GET', '/api/admin/staff'),
  createStaffUser: (payload) => request('POST', '/api/admin/staff', { body: payload, includeCsrf: true }),
  updateStaffUser: (id, payload) => request('PATCH', `/api/admin/staff/${id}`, { body: payload, includeCsrf: true }),
  getAuditLogs: (limit = 50) => request('GET', `/api/admin/audit-logs?limit=${limit}`),
}
