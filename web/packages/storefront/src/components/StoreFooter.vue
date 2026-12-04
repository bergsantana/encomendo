<script setup lang="ts">
/**
 * StoreFooter is "Rodapé" (ADR 0037): the end of the store page with the
 * parts the owner turned on and that have something to show: the brand (logo
 * or name, as the header's `brand` says), "Sobre nós" (line breaks kept, as
 * text), the contact (an e-mail as `mailto:`, a phone as `tel:` shown as
 * "(11) 98765-4321", the store's own `wa.me` link and the pickup address),
 * the social links (Tabler brand icons, each named "{Rede} da loja (abre em
 * nova aba)") and a photo, either a banner above the footer or behind it
 * under `shade` percent of black (30 to 80, 60 when the owner set none). Nothing is
 * drawn for an absent part, and a footer with nothing left draws nothing (a
 * banner photo alone is just the photo; a background photo with no words is
 * not drawn). All
 * text is shown as text; an address or link that does not parse is dropped.
 * Colours are `--store-footer-bg` and `--store-footer-ink` (graphite and white
 * without a theme); over a photo the words are white on the black shade, so
 * they read on any picture.
 *
 * Order: the banner photo with its words, the highlight band ("Destaque do
 * rodapé"), then the columns. The banner words (`image.title`, `image.text`,
 * banner mode only) sit on the right half of the photo from 768 px, over a
 * black scrim of at least 60 %, and under the whole photo in the footer's own
 * colours below that, so a phone still sees the photo: white text
 * on 30 % black over a white photo is 2.2:1, on 60 % it is 5.7:1, so the scrim
 * under the words never follows the owner's shade below 60 and the words never
 * sit on the bare photo. The highlight (a bold uppercase title, a divider, a
 * text, and a small note) takes the footer colours and needs no photo; the
 * note is the footer ink at a smaller size, never at a reduced opacity, so it
 * keeps the footer's own contrast.
 *
 * The legal row (ADR 0043, phase 4) is the last row of every footer: "Privacidade"
 * (a link to Encomendo's notice, when `privacyHref` is given) and "Preferências
 * de privacidade" (a button, when `preferences` is on, that says `preferences`
 * so the page opens its measuring notice). A store with no footer (or one with
 * nothing to draw) still gets the row, as a thin line of its own at the end of
 * the page in the secondary text colour, so every style shows it.
 */
import type { HeaderBrand, SocialNetwork, StorePageFooter } from '@encomendo/api'
import {
  IconBrandFacebook,
  IconBrandInstagram,
  IconBrandLinkedin,
  IconBrandPinterest,
  IconBrandTiktok,
  IconBrandWhatsapp,
  IconBrandX,
  IconBrandYoutube,
  IconMail,
  IconMapPin,
  IconPhone,
  IconWorld,
} from '@tabler/icons-vue'
import { computed, useId, type Component } from 'vue'

import { socialLabel } from '../appearance/targets'
import { initials, safeExternalUrl, safeMailbox, safeUrl, safeWhatsappUrl } from '../format'
import { focalPosition } from '../presentations/parts/hero'

const props = withDefaults(
  defineProps<{
    /** footer is the owner's Rodapé; absent when the page has none, and then only the legal row can draw. */
    footer?: StorePageFooter
    /** name is the store's name, shown when the brand is on and there is no logo. */
    name: string
    logoUrl?: string
    /** brand is the header's brand choice, so the footer shows the same: logo and name, the logo, or the name. */
    brand?: HeaderBrand
    /** privacyHref is where "Privacidade" leads; left out, the link is not drawn. */
    privacyHref?: string
    /** preferences draws "Preferências de privacidade": the store measures its ads and the client may change the answer. */
    preferences?: boolean
  }>(),
  { footer: undefined, logoUrl: undefined, brand: 'logo_name', privacyHref: undefined, preferences: false },
)

const emit = defineEmits<{
  /** preferences is a click on "Preferências de privacidade". */
  preferences: []
  /** privacy is a plain click on "Privacidade": the app opens the notice without a page load, which would lose an arrival not yet answered for. */
  privacy: []
}>()

/** openPrivacy lets a new-tab or modified click follow the link and takes a plain one for the app. */
function openPrivacy(event: MouseEvent): void {
  if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return
  event.preventDefault()
  emit('privacy')
}

const networkIcons: Record<SocialNetwork, Component> = {
  instagram: IconBrandInstagram,
  facebook: IconBrandFacebook,
  tiktok: IconBrandTiktok,
  youtube: IconBrandYoutube,
  x: IconBrandX,
  linkedin: IconBrandLinkedin,
  pinterest: IconBrandPinterest,
  site: IconWorld,
}

const contactId = useId()
const socialId = useId()
const logo = computed(() => safeUrl(props.logoUrl))
const showLogo = computed(() => props.brand !== 'name' && logo.value !== undefined)
const showName = computed(() => props.brand !== 'logo' || logo.value === undefined)
const about = computed(() => (props.footer?.about ?? '').trim())

/** email is the address for the `mailto:` link: one that could add a mailto parameter is dropped, as the server refuses it (`safeMailbox`). */
const email = computed(() => safeMailbox(props.footer?.contact?.email))

/** phone is the number as "(11) 98765-4321" with its `tel:` link, only for 10 or 11 digits. */
const phone = computed(() => {
  const digits = props.footer?.contact?.phone ?? ''
  if (!/^\d{10,11}$/.test(digits)) return undefined
  const split = digits.length - 4
  return { text: `(${digits.slice(0, 2)}) ${digits.slice(2, split)}-${digits.slice(split)}`, href: `tel:+55${digits}` }
})
const whatsapp = computed(() => safeWhatsappUrl(props.footer?.contact?.whatsappUrl))
const address = computed(() => (props.footer?.contact?.address ?? '').trim())
const hasContact = computed(() => email.value !== undefined || phone.value !== undefined || whatsapp.value !== undefined || address.value !== '')

const social = computed(() =>
  (props.footer?.social ?? []).flatMap((link) => {
    const href = safeExternalUrl(link.url)
    return href === undefined ? [] : [{ network: link.network, href, label: socialLabel(link.network) }]
  }),
)

const image = computed(() => {
  const found = props.footer?.image
  const url = safeUrl(found?.url)
  if (found === undefined || url === undefined) return undefined
  // ADR 0037: the photo's shade is 30 to 80 % so the words stay legible; 60 when the owner set none.
  const shade = found.shade === undefined || !Number.isFinite(found.shade) ? 60 : Math.min(80, Math.max(30, found.shade))
  const title = found.mode === 'banner' ? (found.title ?? '').trim() : ''
  const text = found.mode === 'banner' ? (found.text ?? '').trim() : ''
  return {
    url,
    mode: found.mode,
    position: focalPosition(found.focalPoint),
    shade: shade / 100,
    // Under words the scrim is at least 60 % black whatever the owner's shade, so white words keep 4.5:1 on any photo.
    scrim: Math.max(60, shade) / 100,
    title,
    text,
  }
})

/** highlight is the band under the photo: only the parts with something to say, and only with a title or a text. */
const highlight = computed(() => {
  const found = props.footer?.highlight
  const title = (found?.title ?? '').trim()
  const text = (found?.text ?? '').trim()
  if (found === undefined || (title === '' && text === '')) return undefined
  return { title, text, fineprint: (found.fineprint ?? '').trim() }
})
const highlightId = useId()

const hasBrand = computed(() => props.footer?.brand === true)
/** hasText says there are words to draw; a photo alone has nothing to sit under, so it leaves no empty block. */
const hasText = computed(() => hasBrand.value || about.value !== '' || hasContact.value || social.value.length > 0)
const hasContent = computed(() => hasText.value || image.value?.mode === 'banner' || highlight.value !== undefined)
/** safePrivacyHref is the notice's address when it is a path on this store's own host. */
const safePrivacyHref = computed(() => (props.privacyHref?.startsWith('/') === true && !props.privacyHref.startsWith('//') ? props.privacyHref : undefined))
/** hasLegal says there is a "Privacidade" link or a "Preferências de privacidade" button to draw. */
const hasLegal = computed(() => safePrivacyHref.value !== undefined || props.preferences)
const hasWords = computed(() => image.value !== undefined && (image.value.title !== '' || image.value.text !== ''))
</script>

<template>
  <footer
    v-if="hasContent || hasLegal"
    :id="hasContent ? 'rodape' : undefined"
    class="store-footer"
    :class="{ 'store-footer--photo': image?.mode === 'background', 'store-footer--line': !hasContent }"
    :tabindex="hasContent ? -1 : undefined"
    :data-edit-group="hasContent ? 'rodape' : undefined"
  >
    <div
      v-if="image?.mode === 'banner'"
      class="store-footer__photo"
      :class="{ 'store-footer__photo--words': hasWords }"
    >
      <img
        class="store-footer__banner"
        :src="image.url"
        alt=""
        loading="lazy"
        decoding="async"
        :style="{ objectPosition: image.position }"
      >
      <template v-if="hasWords">
        <div
          class="store-footer__scrim"
          :style="{ opacity: image.scrim }"
          aria-hidden="true"
        />
        <div class="store-footer__words">
          <h2
            v-if="image.title"
            class="store-footer__words-title"
          >
            {{ image.title }}
          </h2>
          <p
            v-if="image.text"
            class="store-footer__words-text"
          >
            {{ image.text }}
          </p>
        </div>
      </template>
    </div>
    <section
      v-if="highlight"
      class="store-footer__highlight"
      :aria-labelledby="highlight.title ? highlightId : undefined"
    >
      <div
        class="store-footer__highlight-body"
        :class="{ 'store-footer__highlight-body--pair': highlight.title && highlight.text }"
      >
        <h2
          v-if="highlight.title"
          :id="highlightId"
          class="store-footer__highlight-title"
        >
          {{ highlight.title }}
        </h2>
        <p
          v-if="highlight.text"
          class="store-footer__highlight-text"
        >
          {{ highlight.text }}
        </p>
      </div>
      <p
        v-if="highlight.fineprint"
        class="store-footer__highlight-note"
      >
        {{ highlight.fineprint }}
      </p>
    </section>
    <div
      v-if="hasText"
      class="store-footer__ground"
    >
      <template v-if="image?.mode === 'background'">
        <img
          class="store-footer__background"
          :src="image.url"
          alt=""
          loading="lazy"
          decoding="async"
          :style="{ objectPosition: image.position }"
        >
        <div
          class="store-footer__shade"
          :style="{ opacity: image.shade }"
          aria-hidden="true"
        />
      </template>
      <div class="store-footer__inner">
        <section
          v-if="hasBrand || about"
          class="store-footer__about"
        >
          <div
            v-if="hasBrand"
            class="store-footer__brand"
          >
            <img
              v-if="showLogo"
              class="store-footer__logo"
              :src="logo"
              :alt="showName ? '' : `Logo de ${name}`"
            >
            <span
              v-else-if="brand === 'logo_name'"
              class="store-footer__initials"
              aria-hidden="true"
            >{{ initials(name) }}</span>
            <p
              v-if="showName"
              class="store-footer__name"
            >
              {{ name }}
            </p>
          </div>
          <p
            v-if="about"
            class="store-footer__text"
          >
            {{ about }}
          </p>
        </section>

        <section
          v-if="hasContact"
          class="store-footer__contact"
          :aria-labelledby="contactId"
        >
          <h2
            :id="contactId"
            class="store-footer__title"
          >
            Contato
          </h2>
          <ul class="store-footer__list">
            <li v-if="email">
              <a
                class="store-footer__link"
                :href="`mailto:${email}`"
              >
                <IconMail
                  :size="20"
                  aria-hidden="true"
                />
                {{ email }}
              </a>
            </li>
            <li v-if="phone">
              <a
                class="store-footer__link"
                :href="phone.href"
              >
                <IconPhone
                  :size="20"
                  aria-hidden="true"
                />
                {{ phone.text }}
              </a>
            </li>
            <li v-if="whatsapp">
              <a
                class="store-footer__link"
                :href="whatsapp"
                target="_blank"
                rel="noopener noreferrer"
              >
                <IconBrandWhatsapp
                  :size="20"
                  aria-hidden="true"
                />
                WhatsApp
                <span class="enc-visually-hidden"> (abre em nova aba)</span>
              </a>
            </li>
            <li v-if="address">
              <p class="store-footer__address">
                <IconMapPin
                  :size="20"
                  aria-hidden="true"
                />
                <span>{{ address }}</span>
              </p>
            </li>
          </ul>
        </section>

        <section
          v-if="social.length > 0"
          class="store-footer__social"
          :aria-labelledby="socialId"
        >
          <h2
            :id="socialId"
            class="store-footer__title"
          >
            Redes sociais
          </h2>
          <ul class="store-footer__icons">
            <li
              v-for="link in social"
              :key="link.network"
            >
              <a
                class="store-footer__icon"
                :href="link.href"
                target="_blank"
                rel="noopener noreferrer"
                :aria-label="`${link.label} da loja (abre em nova aba)`"
              >
                <component
                  :is="networkIcons[link.network]"
                  :size="24"
                  aria-hidden="true"
                />
              </a>
            </li>
          </ul>
        </section>
      </div>
    </div>
    <nav
      v-if="hasLegal"
      class="store-footer__legal"
      aria-label="Privacidade"
    >
      <a
        v-if="safePrivacyHref"
        class="store-footer__legal-item"
        :href="safePrivacyHref"
        @click="openPrivacy"
      >Privacidade</a>
      <button
        v-if="preferences"
        type="button"
        class="store-footer__legal-item"
        @click="emit('preferences')"
      >
        Preferências de privacidade
      </button>
    </nav>
  </footer>
</template>

<style scoped>
.store-footer {
  container: store-footer / inline-size;
  margin-top: 32px;
}
.store-footer:focus {
  outline: none;
}
/* Without a footer to draw, the legal row is a thin line of its own in the page's secondary text colour. */
.store-footer--line {
  margin-top: 16px;
}
/* The legal row is the footer's last row: its own band in the footer colours, so it reads on any photo or colour. */
.store-footer__legal {
  box-sizing: border-box;
  display: flex;
  flex-wrap: wrap;
  gap: 0 24px;
  padding-inline: max(16px, calc((100cqi - 1200px) / 2));
  background: var(--store-footer-bg, var(--store-graphite, #1b1d20));
  color: var(--store-footer-ink, var(--store-white, #fff));
  border-top: 1px solid color-mix(in srgb, currentcolor 20%, transparent);
}
.store-footer--line .store-footer__legal {
  background: transparent;
  color: var(--enc-ink-secondary);
  border-top: 0;
}
.store-footer__legal-item {
  display: inline-flex;
  align-items: center;
  min-height: 48px;
  padding: 0;
  border: 0;
  background: none;
  color: inherit;
  font: inherit;
  text-decoration: underline;
  text-underline-offset: 3px;
  cursor: pointer;
}
.store-footer__photo {
  position: relative;
  min-height: 160px;
  overflow: hidden;
  background: var(--store-footer-bg, var(--store-graphite, #1b1d20));
}
.store-footer__banner {
  display: block;
  width: 100%;
  height: 160px;
  object-fit: cover;
}
/*
 * On a phone the banner photo stays whole and the words come under it, on
 * the footer's own colours: a short banner covered by its words would hide
 * the photo the owner chose (owner's review, 2026-12-02). From 768 px the
 * words sit over the photo's right half, on the scrim.
 */
.store-footer__scrim {
  display: none;
  position: absolute;
  inset: 0;
  background: var(--store-black, #000);
}
.store-footer__words {
  position: relative;
  box-sizing: border-box;
  display: grid;
  gap: 8px;
  width: 100%;
  padding-block: 24px;
  padding-inline: max(16px, calc((100cqi - 1200px) / 2));
  color: var(--store-footer-ink, var(--store-white, #fff));
}
.store-footer__words-title,
.store-footer__words-text {
  margin: 0;
  overflow-wrap: anywhere;
}
.store-footer__words-title {
  font-family: var(--store-display-font, inherit);
  font-size: 22px;
  font-weight: 700;
  line-height: 1.2;
}
.store-footer__words-text {
  max-width: 60ch;
  font-size: 16px;
  white-space: pre-line;
}
.store-footer__highlight {
  box-sizing: border-box;
  display: grid;
  gap: 12px;
  padding-block: 20px;
  padding-inline: max(16px, calc((100cqi - 1200px) / 2));
  background: var(--store-footer-bg, var(--store-graphite, #1b1d20));
  color: var(--store-footer-ink, var(--store-white, #fff));
  border-bottom: 1px solid color-mix(in srgb, currentcolor 20%, transparent);
}
.store-footer__highlight-body {
  display: grid;
  gap: 8px;
}
.store-footer__highlight-title,
.store-footer__highlight-text,
.store-footer__highlight-note {
  margin: 0;
  overflow-wrap: anywhere;
}
.store-footer__highlight-title {
  font-family: var(--store-display-font, inherit);
  font-size: 18px;
  font-weight: 800;
  letter-spacing: 0.02em;
  text-transform: uppercase;
}
.store-footer__highlight-text {
  font-size: 16px;
}
/* The note keeps the footer's own ink: a smaller size sets it apart without lowering its contrast. */
.store-footer__highlight-note {
  font-size: 13px;
}
.store-footer__ground {
  position: relative;
  overflow: hidden;
  background: var(--store-footer-bg, var(--store-graphite, #1b1d20));
  color: var(--store-footer-ink, var(--store-white, #fff));
}
.store-footer--photo .store-footer__ground {
  color: var(--store-white, #fff);
}
.store-footer__background {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  object-fit: cover;
}
.store-footer__shade {
  position: absolute;
  inset: 0;
  background: var(--store-black, #000);
}
.store-footer__inner {
  position: relative;
  box-sizing: border-box;
  display: grid;
  gap: 24px;
  padding-block: 32px;
  padding-inline: max(16px, calc((100cqi - 1200px) / 2));
}
.store-footer__inner > section {
  min-width: 0;
}
.store-footer__brand {
  display: flex;
  align-items: center;
  gap: 12px;
}
.store-footer__logo,
.store-footer__initials {
  flex: none;
  width: 48px;
  height: 48px;
  border-radius: var(--enc-radius-card);
  background: var(--store-white, #fff);
}
.store-footer__logo {
  object-fit: contain;
}
.store-footer__initials {
  display: grid;
  place-items: center;
  background: color-mix(in srgb, currentcolor 18%, transparent);
  font-weight: 700;
}
.store-footer__name {
  margin: 0;
  font-family: var(--store-display-font, inherit);
  font-size: 22px;
  font-weight: 700;
  overflow-wrap: anywhere;
}
.store-footer__text {
  margin: 12px 0 0;
  max-width: 60ch;
  white-space: pre-line;
  overflow-wrap: anywhere;
}
.store-footer__title {
  margin: 0 0 8px;
  font-family: var(--store-display-font, inherit);
  font-size: 18px;
}
.store-footer__list,
.store-footer__icons {
  display: grid;
  gap: 4px;
  margin: 0;
  padding: 0;
  list-style: none;
}
.store-footer__icons {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
.store-footer__link,
.store-footer__address {
  display: flex;
  align-items: center;
  gap: 8px;
  min-height: 44px;
  margin: 0;
  color: inherit;
  overflow-wrap: anywhere;
}
.store-footer__link {
  text-decoration: underline;
  text-underline-offset: 3px;
}
.store-footer__address {
  align-items: flex-start;
  padding-top: 10px;
}
.store-footer__address svg {
  flex: none;
}
.store-footer__icon {
  display: grid;
  place-items: center;
  width: 48px;
  height: 48px;
  border: 1px solid color-mix(in srgb, currentcolor 60%, transparent);
  border-radius: var(--enc-radius-card);
  color: inherit;
}
.store-footer__icon:hover {
  background: color-mix(in srgb, currentcolor 14%, transparent);
}
@container store-footer (min-width: 641px) {
  .store-footer__banner {
    height: 220px;
  }
  .store-footer__photo {
    min-height: 220px;
  }
  .store-footer__highlight-body--pair {
    grid-template-columns: minmax(0, 2fr) minmax(0, 3fr);
    align-items: center;
    gap: 0;
  }
  .store-footer__highlight-body--pair .store-footer__highlight-text {
    padding-inline-start: 24px;
    border-inline-start: 1px solid color-mix(in srgb, currentcolor 45%, transparent);
  }
  .store-footer__highlight-body--pair .store-footer__highlight-title {
    padding-inline-end: 24px;
  }
  .store-footer__inner {
    grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
    gap: 32px;
  }
}
/* From 768 px the words take the right half, over a left-to-right scrim that is already full where they start. */
@container store-footer (min-width: 768px) {
  .store-footer__photo--words {
    display: flex;
    align-items: center;
  }
  .store-footer__photo--words .store-footer__banner {
    position: absolute;
    inset: 0;
    height: 100%;
  }
  .store-footer__scrim {
    display: block;
    background: linear-gradient(to right, transparent 30%, var(--store-black, #000) 50%);
  }
  .store-footer__words {
    color: var(--store-white, #fff);
    box-sizing: border-box;
    width: 50%;
    margin-inline-start: 50%;
    padding-inline: 32px max(16px, calc((100cqi - 1200px) / 2));
  }
  .store-footer__words-title {
    font-size: 30px;
  }
}
</style>
