// What the API takes for a WhatsApp number: 55, a two-digit DDD and 8 or 9 digits
// (docs/api/openapi.yaml: CustomerPhone).
const apiPhone = /^55[1-9]{2}\d{8,9}$/

/**
 * whatsappDigits turns what a person typed ("(92) 99123-4567") into the
 * digits the API takes ("5592991234567"): only digits, with the country code
 * 55 added when the number starts at the DDD. It does not judge the number;
 * `isWhatsappNumber` does.
 */
export function whatsappDigits(text: string): string {
  const digits = text.replace(/\D/g, '')
  // A number with country code has 12 or 13 digits; DDD 55 alone is 10 or 11.
  return digits.startsWith('55') && digits.length >= 12 ? digits : `55${digits}`
}

/** isWhatsappNumber says whether a typed number, with DDD, has the shape the API accepts. */
export function isWhatsappNumber(text: string): boolean {
  return text.replace(/\D/g, '') !== '' && apiPhone.test(whatsappDigits(text))
}
