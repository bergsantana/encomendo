/**
 * presentationKeys are the store page styles the web registry may know, equal
 * to the Go registry's keys (`backend/internal/domain/portal/presentation.go`,
 * ADR 0036); `registry.test.ts` guards the match. Padrão has no key.
 */
export const presentationKeys = ['motos_cruiser_1', 'motos_cruiser_2', 'motos_sport'] as const

/** StyleKey is one key of a style with code behind it: Custom, Clássica or Esportiva. */
export type StyleKey = (typeof presentationKeys)[number]
