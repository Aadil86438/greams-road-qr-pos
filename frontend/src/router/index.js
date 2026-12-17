import { createRouter, createWebHistory } from 'vue-router'

const routes = [
  {
    path: '/',
    name: 'Launcher',
    component: () => import('@/views/LandingView.vue'),
  },
  {
    path: '/t/:tableToken',
    name: 'CustomerOrder',
    component: () => import('@/views/CustomerView.vue'),
  },
  {
    path: '/kitchen',
    name: 'KitchenDisplay',
    component: () => import('@/views/KitchenView.vue'),
  },
  {
    path: '/counter',
    name: 'CounterPOS',
    component: () => import('@/views/CounterView.vue'),
  },
  {
    path: '/admin',
    redirect: '/counter',
  },
]

const router = createRouter({
  history: createWebHistory(),
  routes,
  scrollBehavior() {
    return { top: 0 }
  },
})

export default router
