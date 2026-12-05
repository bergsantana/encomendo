export { default as AboutStore } from './components/AboutStore.vue'
export { default as AwaitingPayment } from './components/AwaitingPayment.vue'
export { default as CartBar } from './components/CartBar.vue'
export { default as FitsStep } from './components/FitsStep.vue'
export { default as ItemCard } from './components/ItemCard.vue'
export { default as ItemDetail } from './components/ItemDetail.vue'
export { default as KitCard } from './components/KitCard.vue'
export { default as KitDetail } from './components/KitDetail.vue'
export { default as OptionChoices } from './components/OptionChoices.vue'
export { default as OptionsSheet } from './components/OptionsSheet.vue'
export { default as OrderSummary } from './components/OrderSummary.vue'
export { default as PaymentBlock } from './components/PaymentBlock.vue'
export { default as ProductPrice } from './components/ProductPrice.vue'
export { default as StoreFooter } from './components/StoreFooter.vue'
export { default as StoreHeader } from './components/StoreHeader.vue'
export { default as ShippingCalculator } from './components/ShippingCalculator.vue'
export { default as ShippingOptions } from './components/ShippingOptions.vue'
export { default as SwapSheet } from './components/SwapSheet.vue'
export { default as TrackingItems } from './components/TrackingItems.vue'
export { default as TrackingShipments } from './components/TrackingShipments.vue'
export { default as TrackingSteps } from './components/TrackingSteps.vue'
export { checkoutKindWords, checkoutLabel, checkoutThing, minimumWords, missingToMinimum } from './checkout'
export { countWords, formatDays, formatDeadline, formatInstantDate, formatInstantTime, formatMoney, formatSignedDifference, formatWeekdayDate, initials, safeExternalUrl, safeUrl, safeWhatsappUrl } from './format'
export { defaultCatalogDisplay, priceLines } from './priceDisplay'
export type { PriceLine, PricedProduct, PriceState, PriceView } from './priceDisplay'
export type { MoneyValue } from './format'
export { itemStateWords } from './itemStates'
export { cepErrorWords, correiosCepSearch, daysLine, isCep, normalizeCep } from './shipping'
export type { ShippingView } from './shipping'
export { missingOptions } from './options'
export type { OptionPick } from './options'
export { default as StoreFrame } from './presentations/StoreFrame.vue'
export { default as StoreHome } from './presentations/StoreHome.vue'
export { default as CatalogBrowser } from './presentations/parts/CatalogBrowser.vue'
export { default as StoreStrip } from './presentations/parts/StoreStrip.vue'
export { stripIconComponents } from './presentations/parts/stripIcons'
export type { CatalogState, FitsState, HomeCart, HomeLinks, HomeTarget, HomeView, StoreHomeEmits, StoreHomeProps } from './presentations/homeContract'
export { presentationKeys } from './presentations/keys'
export type { StyleKey } from './presentations/keys'
export { presentationFor } from './presentations/registry'
export type { StyleEntry } from './presentations/registry'
export { brandStyle, contrastWithWhite, paletteColours, paletteHex, paletteHexFor, paletteNames } from './palette'
export {
  adjustContrast,
  contrast,
  contrastIssues,
  contrastRules,
  formatRatio,
  isDark,
  normalizeHex,
  presetFor,
  readableOn,
  roleLabel,
  themePresets,
  themeRoles,
  themeVariables,
  withColour,
} from './appearance/theme'
export type { ContrastIssue, ContrastRule, ThemePresetEntry, ThemeRole } from './appearance/theme'
export {
  defaultCartLabel,
  defaultHeroLabel,
  externalUrlProblem,
  fitAnchor,
  infoHasContent,
  sectionAnchors,
  sectionLabel,
  sectionTargets,
  socialLabel,
  socialNetworks,
  stripIcons,
  targetAvailable,
} from './appearance/targets'
export type { SectionState } from './appearance/targets'
