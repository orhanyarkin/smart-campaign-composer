import { runeCount, type ContentField, type RenderContext } from '../api/campaigns'

// The live counters (FR-CNT-10): the same worst-case render as the backend's
// internal/content/limits.go, so the number on screen is the one the validator counts.
// It is information; the backend's check is the authority (FR-CNT-03).

export const LIMITS: Record<ContentField, number> = {
  'sms.body': 160,
  'email.subject': 80,
  'email.body': 2000,
}

/** The longer of the audience's longest name and the fallback, by runes. */
export function worstName(rc: RenderContext): string {
  return runeCount(rc.longest_name) > runeCount(rc.fallback) ? rc.longest_name : rc.fallback
}

function render(text: string, name: string, link: string): string {
  return text.replaceAll('{{first_name}}', name).replaceAll('{{campaign_url}}', link)
}

/** A field's text as the recipient with the worst-case name gets it, footer included. */
export function rendered(field: ContentField, text: string, rc: RenderContext): string {
  const name = worstName(rc)
  switch (field) {
    case 'sms.body':
      return render(text, name, rc.sms_link) + rc.sms_footer
    case 'email.subject':
      return render(text, name, '')
    case 'email.body':
      return render(text, name, rc.email_link) + rc.email_footer
  }
}

/** The worst-case length of a field, in runes. */
export function worstLength(field: ContentField, text: string, rc: RenderContext): number {
  return runeCount(rendered(field, text, rc))
}
