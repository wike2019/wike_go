import { createRouter, createWebHashHistory } from 'vue-router'
import Layout from '@/layout/index.vue'
import NotFound from '@/components/NotFound.vue'

declare module 'vue-router' {
  interface RouteMeta {
    title?: string
    icon?: string
    hidden?: boolean
  }
}

export const LAYOUT_ROUTE_NAME = 'layout'
export const LOGIN_ROUTE_NAME = 'login'

// 业务路由由菜单数据动态注册到 layout 下，见 menuRoutes.ts
const router = createRouter({
  history: createWebHashHistory(),
  routes: [
    {
      path: '/login',
      name: LOGIN_ROUTE_NAME,
      component: () => import('@/views/login/index.vue'),
      meta: { title: '登录' },
    },
    {
      path: '/session-error',
      name: 'sessionError',
      component: () => import('@/components/SessionError.vue'),
      meta: { title: '加载失败' },
    },
    {
      path: '/',
      name: LAYOUT_ROUTE_NAME,
      component: Layout,
      children: [
        { path: 'forbidden', name: 'forbidden', component: () => import('@/components/Forbidden.vue'), meta: { title: '无权访问' } },
        { path: ':pathMatch(.*)*', name: 'notFound', component: NotFound, meta: { title: '404' } },
      ],
    },
  ],
})

router.afterEach((to) => {
  document.title = to.meta.title ? `${to.meta.title} - Wike Admin` : 'Wike Admin'
})

export default router
