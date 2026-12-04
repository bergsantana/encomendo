import type { Permission } from '@encomendo/api'
import type { NavigationGuard, RouteLocationNormalized } from 'vue-router'

import { useSessionStore } from '../stores/session'
import { pathWithoutFragment, safeRedirect } from './redirect'

declare module 'vue-router' {
  interface RouteMeta {
    /** requiresAuth sends signed-out users to login. Child routes inherit it. */
    requiresAuth?: boolean
    /**
     * requiresStore sends a member with no store selected (right after
     * sign-up, or with several stores and none chosen) to the store picker.
     * Store routes would answer `tenant_required` anyway (ADR 0010). A
     * suspended store counts as none: it is never entered (ADR 0022).
     */
    requiresStore?: boolean
    /**
     * permission hides the screen from roles that lack it. It implies
     * requiresAuth, and it only hides UI: the API checks the permission again.
     */
    permission?: Permission
    /**
     * anyPermission hides the screen from roles that have none of these. A
     * screen with parts for different roles uses it: Configurações is the
     * Dono's (`settings:write`), the Admin reaches only its "Remuneração por
     * postagem" (`shipping:fee`, ADR 0040), and any role that reads Anúncios
     * (`ads:read`, ADR 0043) reaches that section. Like `permission`, it
     * implies requiresAuth and only hides UI.
     */
    anyPermission?: Permission[]
    /** guestOnly sends a signed-in member to the home screen, as login does. */
    guestOnly?: boolean
    /** hideBottomNav leaves out the phone's bottom navigation bar: the screen has its own sticky bottom bar. */
    hideBottomNav?: boolean
    /**
     * wide lifts the page column's 1200 px cap (`--enc-content-max`) to 1680 px
     * for this screen only: Página da loja holds a rail, a preview and a panel
     * side by side at 1360 px and up (ADR 0036).
     */
    wide?: boolean
  }
}

/** AuthGuardRoutes names the routes the guard redirects to. */
export interface AuthGuardRoutes {
  /**
   * login receives the original path, without its fragment, in the
   * `redirect` query. It must be a public top-level route: under a
   * `requiresAuth` parent it would redirect to itself forever.
   */
  login: string
  /**
   * home is where a member lands without the permission, and where a
   * signed-in member opening login lands when there is no `redirect`. It must
   * not need a permission itself.
   */
  home: string
  /** storePicker receives the original path in `redirect`. It must not require a store. */
  storePicker: string
}

/**
 * createAuthGuard returns a navigation guard that first restores the session
 * from the refresh cookie (once per page load, so a reload of a deep link
 * keeps the page), then checks `guestOnly`, `requiresAuth`, `requiresStore`
 * `permission` and `anyPermission` on every matched route record, not on the merged
 * `to.meta`, so a child can never drop its parent's requirement.
 */
export function createAuthGuard(routes: AuthGuardRoutes): NavigationGuard {
  return async (to) => {
    const session = useSessionStore()
    await session.restore()

    if (needs(to, 'guestOnly')) return session.isSignedIn ? (safeRedirect(to.query.redirect) ?? { name: routes.home }) : true

    const permissions = to.matched.flatMap((record) => record.meta.permission ?? [])
    const anyOf = to.matched.flatMap((record) => (record.meta.anyPermission === undefined ? [] : [record.meta.anyPermission]))
    const back = { redirect: pathWithoutFragment(to.fullPath) }

    if ((permissions.length > 0 || anyOf.length > 0 || needs(to, 'requiresAuth')) && !session.isSignedIn) return { name: routes.login, query: back }
    if (needs(to, 'requiresStore') && (session.tenant === null || session.tenantSuspended)) return { name: routes.storePicker, query: back }
    if (!permissions.every((permission) => session.can(permission))) return { name: routes.home }
    if (!anyOf.every((list) => list.some((permission) => session.can(permission)))) return { name: routes.home }
    return true
  }
}

function needs(to: RouteLocationNormalized, flag: 'guestOnly' | 'requiresAuth' | 'requiresStore'): boolean {
  return to.matched.some((record) => record.meta[flag] === true)
}
