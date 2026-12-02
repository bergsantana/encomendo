import type { StripIcon } from '@encomendo/api'
import {
  IconBrandWhatsapp,
  IconCalendar,
  IconClock,
  IconHeadset,
  IconHeart,
  IconPackage,
  IconShieldCheck,
  IconStar,
  IconTool,
  IconTruck,
  IconUsers,
  IconVideo,
} from '@tabler/icons-vue'
import type { Component } from 'vue'

/**
 * stripIconComponents draws each icon of the strip's fixed list with a Tabler
 * outline icon. Its keys equal `stripIcons` in `appearance/targets.ts` and the
 * backend's `StripIcon` constants (`stripIcons.test.ts`); the server sends only
 * these names, so a name outside the list draws no icon.
 */
export const stripIconComponents: Record<StripIcon, Component> = {
  video: IconVideo,
  headset: IconHeadset,
  users: IconUsers,
  calendar: IconCalendar,
  truck: IconTruck,
  shield: IconShieldCheck,
  tool: IconTool,
  clock: IconClock,
  star: IconStar,
  whatsapp: IconBrandWhatsapp,
  package: IconPackage,
  heart: IconHeart,
}
