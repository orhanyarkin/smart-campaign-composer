// What the marketer reads about a rejected answer (D-21). Each content problem carries
// a code; its message is the repair note written for the model and never reaches the
// screen. These sentences are written for the marketer, about the last attempt, in the
// past tense, and end with a period (ui-taste "Writing for the marketer"). The codes
// are the backend's content.Codes; src/testdata/problem_codes.json lists them for both
// sides' tests.

import { LIMITS } from '../composables/useLimits'
import type { ContentField } from './campaigns'

export interface FieldProblem {
  field: string
  code: string
  /** The repair note for the model. Kept for the record; never shown. */
  message: string
}

const FIELD_NAMES: Record<ContentField, string> = {
  'sms.body': 'SMS',
  'email.subject': 'E-posta konusu',
  'email.body': 'E-posta metni',
}

function fieldName(field: string): string {
  return field in FIELD_NAMES ? FIELD_NAMES[field as ContentField] : 'Metin'
}

const number = new Intl.NumberFormat('tr-TR')

/**
 * One sentence per code; `f` is the field's name ("SMS", "E-posta konusu"), `field` its
 * path, for the limit a field went over.
 */
export const PROBLEM_SENTENCES: Record<string, (f: string, field: string) => string> = {
  shape: () => 'Yanıt beklenen biçimde değildi.',
  empty: (f) => `${f} boş kalmıştı.`,
  multiline_subject: () => 'E-posta konusu birden fazla satıra yayılmıştı.',
  control_character: (f) => `${f} görünmeyen bir karakter içeriyordu.`,
  placeholder: (f) => `${f} tanınmayan bir kişiselleştirme alanı içeriyordu.`,
  link_in_subject: () => 'E-posta konusuna bağlantı konmuştu. Bağlantı yalnızca metinde olabilir.',
  name_suffix: (f) => `${f} isme ek getirmişti. İsim yalnızca hitap olarak kullanılabilir.`,
  raw_link: (f) =>
    `${f} kendi yazdığı bir bağlantı ya da adres içeriyordu. Bağlantıyı uygulama ekler.`,
  other_digit: (f) => `${f} başka bir alfabenin rakamlarını içeriyordu.`,
  percent_not_in_brief: (f) => `${f} brief'te olmayan bir indirim oranı içeriyordu.`,
  amount_not_in_brief: (f) => `${f} brief'te olmayan bir tutar içeriyordu.`,
  date_not_in_brief: (f) => `${f} brief'te olmayan bir tarih içeriyordu.`,
  too_long: (f, field) =>
    field in LIMITS
      ? `${f} ${number.format(LIMITS[field as ContentField])} karakteri aşıyordu.`
      : `${f} karakter sınırını aşıyordu.`,
  sms_circumflex: () => "SMS'te şapkalı bir harf (â, î, û) vardı. Bu, SMS sayısını artırır.",
  sms_typographic_mark: () =>
    "SMS'te kıvrık tırnak ya da üç nokta gibi bir işaret vardı. Bu, SMS sayısını artırır.",
  sms_outside_tables: () =>
    "SMS'te emoji ya da her SMS'e daha az karakter sığdıran bir karakter vardı. Bu, SMS sayısını artırır.",
  email_circumflex_word: (f) => `${f} brief'te geçmeyen, şapkalı harfli bir kelime içeriyordu.`,
}

/**
 * The same problems in the marketer's own edit (FR-CNT-11): in the present tense, about
 * the text in the field, and with what to do. The edit field shows {{first_name}} and
 * {{campaign_url}}, so these sentences may name them. Rule A does not bind an edit
 * (FR-CNT-17), so its codes never come back for one; they keep a sentence all the same.
 */
export const EDIT_PROBLEM_SENTENCES: Record<string, (f: string, field: string) => string> = {
  shape: () => 'Metin beklenen biçimde değil. Sayfayı yenileyip yeniden deneyin.',
  empty: (f) => `${f} boş olamaz.`,
  multiline_subject: () => 'E-posta konusu tek satır olmalı.',
  control_character: (f) =>
    `${f} görünmeyen bir karakter içeriyor. Başka bir yerden yapıştırdıysanız o kısmı yeniden yazın.`,
  placeholder: (f) =>
    `${f} tanınmayan bir kişiselleştirme alanı içeriyor. Yalnızca {{first_name}} ve {{campaign_url}} kullanılabilir.`,
  link_in_subject: () =>
    'E-posta konusuna bağlantı konamaz. {{campaign_url}} yalnızca metinde kullanılabilir.',
  name_suffix: (f) =>
    `${f} isme ek getiriyor. İsimden sonra virgül ya da boşluk gelmeli: "{{first_name}}," gibi.`,
  // The subject takes no link at all, not even {{campaign_url}} (link_in_subject), so it
  // is told to delete it, not to move it (the slice-reviewer's m10 and the ux-reviewer's
  // R3-1, 11b).
  raw_link: (f, field) =>
    field === 'email.subject'
      ? `${f} bir bağlantı ya da adres içeriyor. Adresi konudan silin. Kampanya bağlantısını yalnızca metne ekleyebilirsiniz.`
      : `${f} bir bağlantı ya da adres içeriyor. Onun yerine {{campaign_url}} yazın.`,
  other_digit: (f) => `${f} başka bir alfabenin rakamlarını içeriyor.`,
  percent_not_in_brief: (f) => `${f} brief'te olmayan bir indirim oranı içeriyor.`,
  amount_not_in_brief: (f) => `${f} brief'te olmayan bir tutar içeriyor.`,
  date_not_in_brief: (f) => `${f} brief'te olmayan bir tarih içeriyor.`,
  too_long: (f, field) =>
    field in LIMITS
      ? `${f} en uzun isimle ${number.format(LIMITS[field as ContentField])} karakteri aşıyor.`
      : `${f} karakter sınırını aşıyor.`,
  sms_circumflex: () => "SMS'te şapkalı bir harf (â, î, û) var. Bu, SMS sayısını artırır.",
  sms_typographic_mark: () =>
    "SMS'te kıvrık tırnak ya da üç nokta gibi bir işaret var. Bu, SMS sayısını artırır.",
  sms_outside_tables: () =>
    "SMS'te emoji ya da her SMS'e daha az karakter sığdıran bir karakter var. Bu, SMS sayısını artırır.",
  email_circumflex_word: (f) => `${f} brief'te geçmeyen, şapkalı harfli bir kelime içeriyor.`,
}

/** The sentence for one problem of an edit; an unknown code gets a general one. */
export function editProblemSentence(p: FieldProblem): string {
  const sentence = EDIT_PROBLEM_SENTENCES[p.code]
  return sentence
    ? sentence(fieldName(p.field), p.field)
    : `${fieldName(p.field)} bir kurala uymuyor.`
}

/** The sentence for one problem; a code the screen does not know gets a general one. */
export function problemSentence(p: FieldProblem): string {
  const sentence = PROBLEM_SENTENCES[p.code]
  return sentence
    ? sentence(fieldName(p.field), p.field)
    : `${fieldName(p.field)} bir kurala uymuyordu.`
}

/** The sentences for a list of problems, each said once, in the order they came. */
export function problemSentences(problems: readonly FieldProblem[]): string[] {
  return [...new Set(problems.map(problemSentence))]
}
