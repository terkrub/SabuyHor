import thDatePickerLocale from 'antd/es/date-picker/locale/th_TH'
import type { PickerLocale } from 'antd/es/date-picker/generatePicker'

/**
 * Display format for Ant Design DatePicker: day, Thai month abbreviation, Buddhist year.
 * Requires `dayjs.extend(buddhistEra)` in main.tsx so `BBBB` resolves to พ.ศ.
 */
export const THAI_DATE_PICKER_FORMAT = 'D MMM BBBB'

/**
 * Thai picker locale with Buddhist year in panel headers (month/year navigation).
 */
export const thaiBuddhistPickerLocale: PickerLocale = {
  ...thDatePickerLocale,
  lang: {
    ...thDatePickerLocale.lang,
    yearFormat: 'BBBB',
    cellYearFormat: 'BBBB',
  },
}
