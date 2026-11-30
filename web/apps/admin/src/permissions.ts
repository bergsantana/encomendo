import type { Permission } from '@encomendo/api'

/**
 * AdminPermission is every permission the admin checks. `audit:read` (Dono
 * and Admin, ADR 0034) is listed by hand because openapi.yaml's Permission
 * enum does not name it yet; once the contract does, this is `Permission`
 * again and the file goes.
 */
export type AdminPermission = Permission | 'audit:read'
