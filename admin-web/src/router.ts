import { createRouter, createWebHistory } from 'vue-router'
import { useSession } from '@/stores/session'

const router = createRouter({
  history: createWebHistory(),
  routes: [
    {
      path: '/login',
      name: 'login',
      component: () => import('@/views/LoginView.vue'),
      meta: { public: true },
    },
    {
      path: '/',
      component: () => import('@/layouts/AdminLayout.vue'),
      children: [
        { path: '', redirect: '/dashboard' },
        { path: 'dashboard', name: 'dashboard', component: () => import('@/views/DashboardView.vue') },
        { path: 'templates', name: 'templates', component: () => import('@/views/TemplatesView.vue') },
        { path: 'batches', name: 'batches', component: () => import('@/views/BatchesView.vue') },
        { path: 'keys', name: 'keys', component: () => import('@/views/KeysView.vue') },
        {
          path: 'fonts',
          name: 'fonts',
          component: () => import('@/views/FontsView.vue'),
          meta: { permission: 'asset.manage' },
        },
        { path: 'card-pool', name: 'card-pool', component: () => import('@/views/CardPoolView.vue') },
        { path: 'orders', name: 'orders', component: () => import('@/views/OrdersView.vue') },
        { path: 'audit', name: 'audit', component: () => import('@/views/AuditView.vue') },
        { path: 'support', name: 'support', component: () => import('@/views/SupportView.vue') },
        { path: 'system', name: 'system', component: () => import('@/views/SystemView.vue') },
      ],
    },
  ],
})

router.beforeEach(async (to) => {
  const session = useSession()
  if (to.meta.public) {
    if (session.admin && to.name === 'login') return { name: 'dashboard' }
    return true
  }
  await session.bootstrap()
  if (!session.admin) {
    return { name: 'login', query: { redirect: to.fullPath } }
  }
  const permission = to.meta.permission as string | undefined
  if (permission && !session.hasPermission(permission)) {
    return { name: 'dashboard' }
  }
  return true
})

export default router
