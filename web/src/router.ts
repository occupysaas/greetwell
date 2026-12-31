import { createRouter, createWebHistory, type RouteMeta, type RouteRecordRaw } from 'vue-router'
import NotFoundPage from './pages/NotFoundPage.vue'
import SignInPage from './pages/SignInPage.vue'
import type { Schemas } from './api/client'
import { useSessionStore } from './stores/session'

declare module 'vue-router' {
  interface RouteMeta {
    /** Message key of the page's name, for its heading and the browser tab. */
    title: string
    /** Can be opened without signing in. */
    public?: boolean
    /** Only for administrators. */
    administrators?: boolean
    /** Only for people with this permission. */
    needs?: Schemas['Permission']
    /** Only for people who see conversations. */
    conversations?: boolean
  }
}

/** Pages in the navigation, in order. */
export const navigation: (RouteRecordRaw & { meta: RouteMeta })[] = [
  { path: '/', meta: { title: 'nav.home' }, component: () => import('./pages/HomePage.vue') },
  { path: '/inbox', meta: { title: 'nav.inbox', conversations: true }, component: () => import('./inbox/InboxPage.vue') },
  { path: '/replies', meta: { title: 'nav.replies', needs: 'write_conversations' }, component: () => import('./replies/RepliesPage.vue') },
  { path: '/help', meta: { title: 'nav.help' }, component: () => import('./help/HelpPage.vue') },
  { path: '/reports', meta: { title: 'nav.reports', conversations: true }, component: () => import('./reports/ReportsPage.vue') },
  { path: '/contacts', meta: { title: 'nav.contacts', needs: 'see_contacts' }, component: () => import('./contacts/ContactsPage.vue') },
  { path: '/companies', meta: { title: 'nav.companies', needs: 'see_contacts' }, component: () => import('./contacts/CompaniesPage.vue') },
  { path: '/team', meta: { title: 'team.title', administrators: true }, component: () => import('./admin/TeamPage.vue') },
  { path: '/email', meta: { title: 'email.title', administrators: true }, component: () => import('./admin/EmailPage.vue') },
]

export const router = createRouter({
  history: createWebHistory(import.meta.env.BASE_URL),
  routes: [
    ...navigation,
    { path: '/notifications', meta: { title: 'notices.title', conversations: true }, component: () => import('./notifications/NoticesPage.vue') },
    { path: '/account', meta: { title: 'account.title' }, component: () => import('./pages/AccountPage.vue') },
    { path: '/sign-in', meta: { title: 'signIn.title', public: true }, component: SignInPage },
    { path: '/:path(.*)*', meta: { title: 'notFound.title' }, component: NotFoundPage },
  ],
  scrollBehavior: (to, from, saved) => saved ?? (to.path === from.path ? false : { top: 0 }),
})

/** Whether to show a page. The server checks every request itself. */
export function mayOpen(meta: RouteMeta) {
  const session = useSessionStore()
  return (!meta.administrators || !!session.user?.administrator) && (!meta.needs || session.may(meta.needs)) && (!meta.conversations || session.user?.access.conversations !== 'none')
}

/** The page to open after signing in: the `to` in the address, if it is one of ours. */
export const afterSignIn = (to: unknown) => (typeof to === 'string' && /^\/(?![/\\])/.test(to) ? to : '/')

router.beforeEach(async (to) => {
  const session = useSessionStore()
  if (session.status === 'unknown') await session.load()
  if (session.status === 'signedOut' && !to.meta.public) return { path: '/sign-in', query: to.fullPath === '/' ? {} : { to: to.fullPath } }
  if (session.status === 'signedIn' && to.path === '/sign-in') return afterSignIn(to.query.to)
  if (session.status === 'signedIn' && !mayOpen(to.meta)) return '/'
})
