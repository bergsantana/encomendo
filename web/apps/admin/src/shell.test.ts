import { afterEach, describe, expect, it } from 'vitest'

import { inAndroidShell } from './shell'

type WithBridge = { Capacitor?: { isNativePlatform?: () => boolean } }

afterEach(() => {
  delete (window as WithBridge).Capacitor
})

describe('inAndroidShell', () => {
  it('is false in a browser, where Capacitor injects nothing', () => {
    expect(inAndroidShell()).toBe(false)
  })

  it('is false when the bridge says the page is not native', () => {
    ;(window as WithBridge).Capacitor = { isNativePlatform: () => false }
    expect(inAndroidShell()).toBe(false)
  })

  it('is true when the Capacitor bridge says the page is native', () => {
    ;(window as WithBridge).Capacitor = { isNativePlatform: () => true }
    expect(inAndroidShell()).toBe(true)
  })
})
